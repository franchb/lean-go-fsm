package looplab

import (
	"fmt"
	"go/ast"
	"slices"
	"strings"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

// Hook uses an empty target for a general hook. Effect is the sink's literal argument.
type Hook struct{ Phase, Target, Effect string }

func notificationSink(params *ast.FieldList) (string, error) {
	if params.NumFields() == 0 {
		return "", nil
	}
	if params.NumFields() == 1 {
		field := params.List[0]
		fn, ok := field.Type.(*ast.FuncType)
		if ok && len(field.Names) == 1 && field.Names[0].Name != "_" && fn.Results.NumFields() == 0 &&
			fn.Params.NumFields() == 1 && isString(fn.Params.List[0].Type) {
			return field.Names[0].Name, nil
		}
	}
	return "", fmt.Errorf("expected no parameters or one named func(string) notification sink")
}

func notificationEffect(expr ast.Expr, sink, pkg, contextPkg string) (string, error) {
	fail := fmt.Errorf("expected a notification callback with unnamed parameters calling %s(\"effectID\") once", sink)
	fn, ok := expr.(*ast.FuncLit)
	if !ok || len(fn.Body.List) != 1 || fn.Type.Results.NumFields() != 0 || len(fn.Type.Params.List) != 2 {
		return "", fail
	}
	for _, f := range fn.Type.Params.List {
		if len(f.Names) != 0 && (len(f.Names) != 1 || f.Names[0].Name != "_") {
			return "", fail
		}
	}
	ctx := fn.Type.Params.List[0].Type
	event, ptr := fn.Type.Params.List[1].Type.(*ast.StarExpr)
	if !gofactory.Selected(ctx, contextPkg, "Context") || !ptr || !gofactory.Selected(event.X, pkg, "Event") {
		return "", fail
	}
	stmt, ok := fn.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return "", fail
	}
	call, ok := stmt.X.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return "", fail
	}
	id, ok := call.Fun.(*ast.Ident)
	if !ok || id.Name != sink {
		return "", fail
	}
	return literal(call.Args[0])
}

func (t *Table) readHooks(callbacks *ast.CompositeLit, sink, pkg, contextPkg string) error {
	if sink == "" && len(callbacks.Elts) != 0 {
		return fmt.Errorf("callback-free factory requires an empty callback map; declare a func(string) notification sink for hooks")
	}
	seen := make(map[string]bool)
	for _, expr := range callbacks.Elts {
		kv, ok := expr.(*ast.KeyValueExpr)
		if !ok {
			return fmt.Errorf("expected a literal notification hook name")
		}
		key, err := literal(kv.Key)
		if err != nil {
			return err
		}
		if seen[key] {
			return fmt.Errorf("duplicate notification hook %q", key)
		}
		seen[key] = true
		phase, target, _ := strings.Cut(key, "_")
		switch phase {
		case "before", "after":
			if target == "event" {
				target = ""
			} else if !slices.Contains(t.Events, target) {
				return fmt.Errorf("unknown event in hook %q", key)
			}
		case "leave", "enter":
			if target == "state" {
				target = ""
			} else if !slices.ContainsFunc(t.Rows, func(row Row) bool {
				return target == row.Source || target == row.Target
			}) {
				return fmt.Errorf("unknown state in hook %q", key)
			}
		default:
			return fmt.Errorf("unsupported notification hook %q", key)
		}
		effect, err := notificationEffect(kv.Value, sink, pkg, contextPkg)
		if err != nil {
			return fmt.Errorf("hook %q: %w", key, err)
		}
		t.Hooks = append(t.Hooks, Hook{phase, target, effect})
		t.Effects = append(t.Effects, effect)
	}
	slices.Sort(t.Effects)
	t.Effects = slices.Compact(t.Effects)
	return nil
}

// RowEffects expands a handled row in looplab's callback order. The lookup
// keeps the named target distinct from the general hook's empty target.
func (t Table) RowEffects(r Row) []string {
	var out []string
	add := func(phase, target string) {
		for _, key := range []string{target, ""} {
			for _, h := range t.Hooks {
				if h.Phase == phase && h.Target == key {
					out = append(out, h.Effect)
				}
			}
		}
	}
	add("before", r.Event)
	if r.Source != r.Target {
		add("leave", r.Source)
		add("enter", r.Target)
	}
	add("after", r.Event)
	return out
}
