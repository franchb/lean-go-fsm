package looplab

import (
	"fmt"
	"go/ast"
	"slices"
	"strings"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

// Hook uses an empty target for a general hook. Effect is the sink's literal argument.
type Hook struct {
	Async                 bool
	Phase, Target, Effect string
	Veto                  *Veto
}

// Veto identifies the Boolean argument value that cancels a callback.
type Veto struct {
	When   bool
	Reason string
}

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

func (t *Table) readHooks(callbacks *ast.CompositeLit, sink, pkg, contextPkg, errorsPkg string) error {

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
		hook := Hook{Phase: phase, Target: target}
		if fn, ok := kv.Value.(*ast.FuncLit); ok && len(fn.Body.List) > 0 {
			if effect, async, err := readAsync(fn, sink, pkg, contextPkg); err != nil {
				return fmt.Errorf("hook %q: %w", key, err)
			} else if async {
				if phase != "leave" {
					return fmt.Errorf("hook %q: async requires a leave callback", key)
				}
				hook.Async, hook.Effect = true, effect
				t.AsyncOwners = append(t.AsyncOwners, target)
			} else if cond, ok := fn.Body.List[len(fn.Body.List)-1].(*ast.IfStmt); ok {
				if phase != "before" && phase != "leave" {
					return fmt.Errorf("hook %q: veto requires a before or leave callback", key)
				}
				veto, effect, err := readVeto(fn, cond, sink, pkg, contextPkg, errorsPkg)
				if err != nil {
					return fmt.Errorf("hook %q: %w", key, err)
				}
				hook.Effect, hook.Veto = effect, &veto
				t.Reasons = append(t.Reasons, veto.Reason)
			}
		}
		if hook.Veto == nil && !hook.Async {
			if sink == "" {
				return fmt.Errorf("callback-free factory requires an empty callback map; declare a func(string) notification sink for hooks")
			}
			effect, err := notificationEffect(kv.Value, sink, pkg, contextPkg)
			if err != nil {
				return fmt.Errorf("hook %q: %w", key, err)
			}
			hook.Effect = effect
		}
		t.Hooks = append(t.Hooks, hook)
		if hook.Effect != "" {
			t.Effects = append(t.Effects, hook.Effect)
		}
	}
	slices.Sort(t.Reasons)
	t.Reasons = slices.Compact(t.Reasons)
	slices.Sort(t.Effects)
	t.Effects = slices.Compact(t.Effects)
	return nil
}

// RowEffects expands a handled row in looplab's callback order. The lookup
// keeps the named target distinct from the general hook's empty target.
func (t Table) rowHooks(r Row) []Hook {
	var out []Hook
	add := func(phase, target string) {
		for _, key := range []string{target, ""} {
			for _, h := range t.Hooks {
				if h.Phase == phase && h.Target == key {
					out = append(out, h)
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

// RowEffects returns the notifications for a dispatch that passes every callback.
func (t Table) RowEffects(r Row) []string {
	var effects []string
	for _, h := range t.rowHooks(r) {
		if h.Effect != "" {
			effects = append(effects, h.Effect)
		}
	}
	return effects
}

func (t Table) NotificationHooks() []Hook {
	var result []Hook
	for _, h := range t.Hooks {
		if h.Effect != "" {
			result = append(result, h)
		}
	}
	return result
}

type VetoCase struct {
	Row
	Flag    bool
	Reason  string
	Effects []string
}

func (t Table) VetoCases() []VetoCase {
	var cases []VetoCase
	for _, r := range t.Rows {
		for _, flag := range []bool{false, true} {
			var effects []string
			for _, h := range t.rowHooks(r) {
				if h.Effect != "" {
					effects = append(effects, h.Effect)
				}
				if h.Veto != nil && h.Veto.When == flag {
					cases = append(cases, VetoCase{r, flag, h.Veto.Reason, effects})
					break
				}
			}
		}
	}
	return cases
}

// HasVetoFallback reports whether an uncanceled or unavailable combination
// remains outside the explicitly specialized veto cases.
func (t Table) HasVetoFallback() bool {
	return len(t.VetoCases()) < 2*len(t.States)*len(t.Events)
}
