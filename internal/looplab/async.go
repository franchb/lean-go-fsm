package looplab

import (
	"fmt"
	"go/ast"
	"slices"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

// A pending transition retains its original source and trigger until completion.
type PendingRow struct {
	Row
	Name string
}

func readAsync(fn *ast.FuncLit, sink, pkg, ctx string) (string, bool, error) {
	body := fn.Body.List
	expr, ok := body[len(body)-1].(*ast.ExprStmt)
	if !ok {
		return "", false, nil
	}
	call, ok := expr.X.(*ast.CallExpr)
	if !ok {
		return "", false, nil
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Async" {
		return "", false, nil
	}
	fail := fmt.Errorf("expected a leave callback ending with e.Async() and at most one literal notification")
	fields := fn.Type.Params.List
	if len(body) > 2 || fn.Type.Results.NumFields() != 0 || len(fields) != 2 || len(fields[0].Names) != 1 || fields[0].Names[0].Name != "_" || len(fields[1].Names) != 1 || len(call.Args) != 0 || call.Ellipsis.IsValid() {
		return "", false, fail
	}
	event := fields[1].Names[0].Name
	ptr, ok := fields[1].Type.(*ast.StarExpr)
	if !ok || !gofactory.Selected(ptr.X, pkg, "Event") || !gofactory.Selected(fields[0].Type, ctx, "Context") || event == "_" || event == sink || !ident(selector.X, event) {
		return "", false, fail
	}
	if len(body) == 1 {
		return "", true, nil
	}
	emit := statementCall(body[0])
	if emit == nil || sink == "" || !ident(emit.Fun, sink) {
		return "", false, fail
	}
	label, err := literal(emit.Args[0])
	return label, true, err
}

func (t *Table) expandAsync() error {
	if len(t.AsyncOwners) == 0 {
		return nil
	}
	if len(t.Reasons) > 0 || slices.Contains(t.Events, "completeAsync") {
		return fmt.Errorf("async leave requires a veto-free factory and reserves completeAsync")
	}
	for _, r := range t.Rows {
		if !slices.ContainsFunc(t.rowHooks(r), func(h Hook) bool { return h.Async }) {
			continue
		}
		name := fmt.Sprintf("pending_%x_%x_%x", r.Source, r.Event, r.Target)
		if slices.Contains(t.States, name) {
			return fmt.Errorf("reserved pending state %q", name)
		}
		t.Pending = append(t.Pending, PendingRow{r, name})
		t.States = append(t.States, name)
	}
	if len(t.Pending) == 0 {
		return fmt.Errorf("async leave requires a state-changing transition")
	}
	t.Events = append(t.Events, "completeAsync")
	return nil
}

type StepRow struct {
	Row
	Effects []string
}

// StepRows lowers async leave callbacks into two ordinary transitions.
// Looplab stops leave processing immediately when the callback suspends.
func (t Table) StepRows() []StepRow {
	var result []StepRow
	for _, r := range t.Rows {
		i := slices.IndexFunc(t.Pending, func(p PendingRow) bool { return p.Row == r })
		if i < 0 {
			result = append(result, StepRow{r, t.RowEffects(r)})
			continue
		}
		var first, last []string
		suspended := false
		for _, h := range t.rowHooks(r) {
			if h.Phase == "enter" || h.Phase == "after" {
				last = append(last, h.Effect)
				continue
			}
			if suspended {
				continue
			}
			if h.Effect != "" {
				first = append(first, h.Effect)
			}
			suspended = h.Async
		}
		name := t.Pending[i].Name
		result = append(result, StepRow{Row{Source: r.Source, Event: r.Event, Target: name}, first}, StepRow{Row{Source: name, Event: "completeAsync", Target: r.Target}, last})
	}
	return result
}
