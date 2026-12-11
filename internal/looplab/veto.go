package looplab

import (
	"fmt"
	"go/ast"
	"go/token"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

func readVeto(fn *ast.FuncLit, cond *ast.IfStmt, sink, pkg, ctx, errorsPkg string) (Veto, string, error) {
	fail := fmt.Errorf("expected an optional notification and a Boolean e.Args[0] veto with e.Cancel(errors.New(reasonID))")
	fields := fn.Type.Params.List
	if len(fields) != 2 || fn.Type.Results.NumFields() != 0 || len(fn.Body.List) > 2 ||
		len(fields[0].Names) != 1 || fields[0].Names[0].Name != "_" || !gofactory.Selected(fields[0].Type, ctx, "Context") ||
		len(fields[1].Names) != 1 || cond.Init != nil || cond.Else != nil || len(cond.Body.List) != 1 {
		return Veto{}, "", fail
	}
	event := fields[1].Names[0].Name
	ptr, ok := fields[1].Type.(*ast.StarExpr)
	if !ok || !gofactory.Selected(ptr.X, pkg, "Event") || event == "_" || event == sink || event == errorsPkg || errorsPkg == "" || sink == errorsPkg {
		return Veto{}, "", fail
	}
	expr := cond.Cond
	when := true
	if u, ok := expr.(*ast.UnaryExpr); ok && u.Op == token.NOT {
		expr = u.X
		when = false
	}
	cast, ok := expr.(*ast.TypeAssertExpr)
	if !ok || !ident(cast.Type, "bool") {
		return Veto{}, "", fail
	}
	sub, ok := cast.X.(*ast.IndexExpr)
	if !ok || !gofactory.Selected(sub.X, event, "Args") {
		return Veto{}, "", fail
	}
	idx, ok := sub.Index.(*ast.BasicLit)
	if !ok || idx.Kind != token.INT || idx.Value != "0" {
		return Veto{}, "", fail
	}
	cancel := statementCall(cond.Body.List[0])
	if cancel == nil || !gofactory.Selected(cancel.Fun, event, "Cancel") {
		return Veto{}, "", fail
	}
	reason, ok := cancel.Args[0].(*ast.CallExpr)
	if !ok || !gofactory.Selected(reason.Fun, errorsPkg, "New") || len(reason.Args) != 1 || reason.Ellipsis.IsValid() {
		return Veto{}, "", fail
	}
	code, err := literal(reason.Args[0])
	if err != nil {
		return Veto{}, "", err
	}
	var effect string
	if len(fn.Body.List) == 2 {
		call := statementCall(fn.Body.List[0])
		if call == nil || sink == "" || !ident(call.Fun, sink) {
			return Veto{}, "", fail
		}
		effect, err = literal(call.Args[0])
		if err != nil {
			return Veto{}, "", err
		}
	}
	return Veto{when, code}, effect, nil
}

func ident(expr ast.Expr, name string) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == name
}

func statementCall(s ast.Stmt) *ast.CallExpr {
	expr, ok := s.(*ast.ExprStmt)
	if !ok {
		return nil
	}
	call, ok := expr.X.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return nil
	}
	return call
}
