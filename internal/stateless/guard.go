package stateless

import (
	"go/ast"
	"go/token"
	"strconv"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

// Guard is a conjunction of comparisons with the argument on the left.
// An empty conjunction is an unconditional route.
type Guard []Comparison

type Comparison struct {
	Mixed   bool
	Boolean int
	Op      token.Token
	Value   uint8
}

func (c Comparison) matches(x uint8) bool {
	switch c.Op {
	case token.EQL:
		return x == c.Value
	case token.NEQ:
		return x != c.Value
	case token.GTR:
		return x > c.Value
	case token.LSS:
		return x < c.Value
	case token.GEQ:
		return x >= c.Value
	case token.LEQ:
		return x <= c.Value
	default:
		panic("unknown byte comparison")
	}
}

// Matches evaluates the parsed comparisons at a particular byte.
func (g Guard) Matches(x uint8) bool {
	return g.at(x, false)
}

func identName(e ast.Expr) string {
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func byteLiteral(e ast.Expr) (uint8, bool) {
	lit, ok := ast.Unparen(e).(*ast.BasicLit)
	if !ok || lit.Kind != token.INT {
		return 0, false
	}
	n, err := strconv.ParseUint(lit.Value, 0, 8)
	return uint8(n), err == nil
}

func byteArgument(e ast.Expr, args string) bool {
	assert, ok := ast.Unparen(e).(*ast.TypeAssertExpr)
	if !ok || (identName(assert.Type) != "byte" && identName(assert.Type) != "uint8") {
		return false
	}
	index, ok := ast.Unparen(assert.X).(*ast.IndexExpr)
	if !ok || args == "" || identName(index.X) != args {
		return false
	}
	i, ok := byteLiteral(index.Index)
	return ok && i == 0
}

// localByte returns the name bound by x := args[0].(byte) or its uint8 spelling.
func localByte(stmt ast.Stmt, args string) string {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 ||
		!byteArgument(assign.Rhs[0], args) {
		return ""
	}
	id, ok := assign.Lhs[0].(*ast.Ident)
	if !ok || id.Name == "_" || id.Name == args {
		return ""
	}
	return id.Name
}

func (r *reader) guard(e ast.Expr) (Guard, error) {
	f, ok := ast.Unparen(e).(*ast.FuncLit)
	if !ok || f.Type.Params.NumFields() != 2 || len(f.Type.Params.List) != 2 || f.Type.Results.NumFields() != 1 {
		return nil, r.fail(e.Pos(), "expected an inline guard func(context.Context, ...any) bool")
	}
	context, argv := f.Type.Params.List[0], f.Type.Params.List[1]
	result := f.Type.Results.List[0]
	variadic, ok := argv.Type.(*ast.Ellipsis)
	if !gofactory.Selected(context.Type, r.ImportName("context", "context"), "Context") ||
		!ok || identName(variadic.Elt) != "any" || len(argv.Names) != 1 || argv.Names[0].Name == "_" ||
		identName(result.Type) != "bool" || len(result.Names) != 0 {
		return nil, r.fail(e.Pos(), "expected an inline guard func(context.Context, ...any) bool")
	}
	args := argv.Names[0].Name
	stmts := f.Body.List
	var local string
	if len(stmts) == 2 {
		local = localByte(stmts[0], args)
		if local == "" {
			return nil, r.fail(stmts[0].Pos(), "expected a local binding of the first byte argument")
		}
		stmts = stmts[1:]
	}
	if len(stmts) != 1 {
		return nil, r.fail(f.Body.Pos(), "expected a guard returning a conjunction of byte comparisons")
	}
	ret, ok := stmts[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return nil, r.fail(stmts[0].Pos(), "expected a guard returning a conjunction of byte comparisons")
	}
	guard, err := r.comparisons(ret.Results[0], args, local)
	if err != nil {
		return nil, err
	}
	r.predeclared["any"] = variadic.Elt.Pos()
	r.predeclared["bool"] = result.Type.Pos()
	ast.Inspect(f.Body, func(node ast.Node) bool {
		if a, ok := node.(*ast.TypeAssertExpr); ok {
			r.predeclared[identName(a.Type)] = a.Type.Pos()
		}
		return true
	})
	return guard, nil
}

var reverseComparison = map[token.Token]token.Token{
	token.EQL: token.EQL, token.NEQ: token.NEQ, token.LSS: token.GTR,
	token.GTR: token.LSS, token.LEQ: token.GEQ, token.GEQ: token.LEQ,
}

func (r *reader) comparisons(e ast.Expr, args, local string) (Guard, error) {
	if r.model.Signatures != nil {
		if c, ok := booleanArgument(e, args); ok {
			return Guard{c}, nil
		}
	}
	b, ok := ast.Unparen(e).(*ast.BinaryExpr)
	if ok && b.Op == token.LAND {
		left, err := r.comparisons(b.X, args, local)
		if err != nil {
			return nil, err
		}
		right, err := r.comparisons(b.Y, args, local)
		return append(left, right...), err
	}
	if ok {
		if reversed, comparison := reverseComparison[b.Op]; comparison {
			argument := func(e ast.Expr) bool { return byteArgument(e, args) || (local != "" && identName(e) == local) }
			if v, ok := byteLiteral(b.Y); ok && argument(b.X) {
				return Guard{{Op: b.Op, Value: v, Mixed: r.model.Signatures != nil}}, nil
			}
			if v, ok := byteLiteral(b.X); ok && argument(b.Y) {
				return Guard{{Op: reversed, Value: v, Mixed: r.model.Signatures != nil}}, nil
			}
		}
	}
	return nil, r.fail(e.Pos(), "expected a comparison of the first byte argument with an integer literal in 0..255")
}
