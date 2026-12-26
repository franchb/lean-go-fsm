package stateless

import (
	"go/ast"
	"go/token"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

// Selector preserves the source conditions and literal returns before partitioning.
type Selector struct {
	Condition Guard
	Yes, No   *Selector
	Target    string
	Route     int
}

func (s *Selector) assignRoutes(first int, routes *[]Route) {
	if s.Yes == nil {
		s.Route = first + len(*routes)
		*routes = append(*routes, Route{s.Route, &s.Target})
		return
	}
	s.Yes.assignRoutes(first, routes)
	s.No.assignRoutes(first, routes)
}

func (s *Selector) eval(x uint8) int {
	return s.choose(x, false)
}
func (s *Selector) choose(x uint8, flag bool) int {
	for s.Yes != nil {
		if s.Condition.at(x, flag) {
			s = s.Yes
		} else {
			s = s.No
		}
	}
	return s.Route
}

func (r *reader) selector(e ast.Expr) (*Selector, error) {
	const signature = "expected an inline selector func(context.Context, ...any) (stateless.State, error)"
	f, ok := ast.Unparen(e).(*ast.FuncLit)
	if !ok || len(f.Type.Params.List) != 2 || f.Type.Params.NumFields() != 2 || f.Type.Results.NumFields() != 2 || len(f.Type.Results.List) != 2 {
		return nil, r.fail(e.Pos(), signature)
	}
	ctx, argv := f.Type.Params.List[0], f.Type.Params.List[1]
	state, errType := f.Type.Results.List[0], f.Type.Results.List[1]
	variadic, ok := argv.Type.(*ast.Ellipsis)
	ctxPkg := r.ImportName("context", "context")
	if !ok || ctxPkg == "_" || !gofactory.Selected(ctx.Type, ctxPkg, "Context") || identName(variadic.Elt) != "any" ||
		!gofactory.Selected(state.Type, r.Package, "State") || identName(errType.Type) != "error" ||
		len(state.Names) != 0 || len(errType.Names) != 0 {
		return nil, r.fail(e.Pos(), signature)
	}
	outerBound := func(name string) bool {
		_, bound := r.configs[name]
		return bound || r.machine == name
	}
	for _, name := range []string{ctxPkg, r.Package, "any", "error"} {
		if outerBound(name) {
			return nil, r.fail(e.Pos(), "shadowed selector signature name %s", name)
		}
	}
	args, contextName := "", ""
	if len(argv.Names) != 0 {
		args = argv.Names[0].Name
	}
	if len(ctx.Names) != 0 {
		contextName = ctx.Names[0].Name
	}
	if args == "_" {
		args = ""
	}
	if args != "" && args == contextName {
		return nil, r.fail(argv.Pos(), "duplicate selector parameter %s", args)
	}
	r.predeclared["any"] = variadic.Elt.Pos()
	r.predeclared["error"] = errType.Type.Pos()
	var local string
	stmts := f.Body.List
	if len(stmts) > 0 {
		if assign, ok := stmts[0].(*ast.AssignStmt); ok {
			local = localByte(assign, args)
			if local == "" || local == contextName {
				return nil, r.fail(assign.Pos(), "expected a fresh local byte binding")
			}
			stmts = stmts[1:]
		}
	}
	tree, err := r.selectorBlock(stmts, f.Body.Rbrace, args, local)
	if err != nil {
		return nil, err
	}
	// Builtin spellings occur in different scopes. The new local only enters
	// scope after the short declaration's right-hand side.
	var scopeErr error
	ast.Inspect(f.Body, func(n ast.Node) bool {
		var id ast.Expr
		switch node := n.(type) {
		case *ast.TypeAssertExpr:
			id = node.Type
		case *ast.ReturnStmt:
			id = node.Results[1]
		default:
			return scopeErr == nil
		}
		name := identName(id)
		r.predeclared[name] = id.Pos()
		if outerBound(name) || name == args || name == contextName ||
			(name == local && id.Pos() >= stmts[0].Pos()) {
			scopeErr = r.fail(id.Pos(), "expected predeclared %s; shadowed in selector scope", name)
		}
		return scopeErr == nil
	})
	return tree, scopeErr
}

// Each arm must return a destination. An if without else continues with the
// following clauses on its false arm. Explicit else arms may also be nested.
func (r *reader) selectorBlock(stmts []ast.Stmt, end token.Pos, args, local string) (*Selector, error) {
	if len(stmts) == 0 {
		return nil, r.fail(end, "selector path needs a final destination return")
	}
	switch first := stmts[0].(type) {
	case *ast.ReturnStmt:
		if len(stmts) > 1 {
			return nil, r.fail(stmts[1].Pos(), "unexpected statement after selector return")
		}
		if len(first.Results) != 2 {
			return nil, r.fail(first.Pos(), "expected return of a literal destination and nil")
		}
		target, err := r.literal(first.Results[0])
		if err != nil {
			return nil, err
		}
		if identName(first.Results[1]) != "nil" {
			return nil, r.fail(first.Results[1].Pos(), "selector error result must be nil")
		}
		r.selectorTargets = append(r.selectorTargets, target)
		return &Selector{Target: target.value}, nil
	case *ast.IfStmt:
		if first.Init != nil {
			return nil, r.fail(first.Init.Pos(), "selector if initializer is unsupported")
		}
		condition, err := r.comparisons(first.Cond, args, local)
		if err != nil {
			return nil, err
		}
		yes, err := r.selectorBlock(first.Body.List, first.Body.Rbrace, args, local)
		if err != nil {
			return nil, err
		}
		rest := stmts[1:]
		if first.Else != nil {
			if len(rest) != 0 {
				return nil, r.fail(rest[0].Pos(), "unexpected statement after total selector if")
			}
			if block, ok := first.Else.(*ast.BlockStmt); ok {
				rest, end = block.List, block.Rbrace
			} else {
				rest = []ast.Stmt{first.Else}
			}
		}
		no, err := r.selectorBlock(rest, end, args, local)
		if err != nil {
			return nil, err
		}
		return &Selector{Condition: condition, Yes: yes, No: no}, nil
	default:
		return nil, r.fail(first.Pos(), "expected a selector comparison or literal destination return")
	}
}
