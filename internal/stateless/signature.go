package stateless

import (
	"go/ast"
	"go/token"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

// Signature describes the supported per-trigger argument shapes.
type Signature struct {
	Byte bool
	Flag bool
}

func (r *reader) signature(call *ast.CallExpr) error {
	if len(r.model.Declarations) > 0 || len(r.configs) > 0 {
		return r.fail(call.Pos(), "declare trigger signatures before configuring handlers")
	}
	if len(call.Args) == 0 || len(call.Args) > 3 || call.Ellipsis.IsValid() {
		return r.fail(call.Pos(), "expected SetTriggerParameters(trigger[, byte type][, bool type])")
	}
	name, err := r.literal(call.Args[0])
	if err != nil {
		return err
	}
	if r.model.Signatures == nil {
		r.model.Signatures = map[string]Signature{}
	}
	if _, dup := r.model.Signatures[name.value]; dup {
		return r.fail(name.pos, "duplicate signature for %q", name.value)
	}
	var sig Signature
	for i, arg := range call.Args[1:] {
		kind, err := r.paramType(arg)
		if err != nil {
			return err
		}
		switch {
		case kind == "bool" && !sig.Flag:
			sig.Flag = true
		case kind == "byte" && i == 0:
			sig.Byte = true
		default:
			return r.fail(arg.Pos(), "expected at most one byte followed by at most one bool")
		}
	}
	r.model.Signatures[name.value] = sig
	r.model.Guarded = true
	return nil
}

func (r *reader) paramType(expr ast.Expr) (string, error) {
	c, ok := ast.Unparen(expr).(*ast.CallExpr)
	pkg := r.ImportName("reflect", "reflect")
	if !ok || len(c.Args) != 1 || c.Ellipsis.IsValid() || pkg == "" || pkg == r.machine || pkg == r.sink || !gofactory.Selected(c.Fun, pkg, "TypeOf") {
		return "", r.fail(expr.Pos(), "expected reflect.TypeOf(uint8(0)) or reflect.TypeOf(false)")
	}
	arg := ast.Unparen(c.Args[0])
	if name := identName(arg); name == "false" || name == "true" {
		if name == r.sink || name == r.machine {
			return "", r.fail(arg.Pos(), "shadowed Boolean constant %q", name)
		}
		r.predeclared[name] = arg.Pos()
		return "bool", nil
	}
	cast, ok := arg.(*ast.CallExpr)
	if ok && len(cast.Args) == 1 && !cast.Ellipsis.IsValid() {
		name := identName(cast.Fun)
		if _, literal := byteLiteral(cast.Args[0]); literal && (name == "uint8" || name == "byte") {
			if name == r.sink || name == r.machine {
				return "", r.fail(cast.Pos(), "shadowed byte type %q", name)
			}
			r.predeclared[name] = cast.Pos()
			return "byte", nil
		}
	}
	return "", r.fail(arg.Pos(), "unsupported trigger parameter type")
}

func booleanArgument(expr ast.Expr, args string) (Comparison, bool) {
	e := ast.Unparen(expr)
	positive := uint8(1)
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.NOT {
		e = ast.Unparen(u.X)
		positive = 0
	}
	a, ok := e.(*ast.TypeAssertExpr)
	if !ok || identName(a.Type) != "bool" {
		return Comparison{}, false
	}
	x, ok := ast.Unparen(a.X).(*ast.IndexExpr)
	if !ok || args == "" || identName(x.X) != args {
		return Comparison{}, false
	}
	index, ok := byteLiteral(x.Index)
	if !ok || index > 1 {
		return Comparison{}, false
	}
	return Comparison{Boolean: int(index) + 1, Value: positive, Mixed: true}, true
}

// Check every assertion against its declared trigger, including assertions
// below unreachable selector branches. An omitted signature means no arguments.
func (r *reader) checkArguments(event string, args []ast.Expr) error {
	if r.model.Signatures == nil {
		return nil
	}
	sig := r.model.Signatures[event]
	flagIndex := uint8(0)
	if sig.Byte {
		flagIndex = 1
	}
	var err error
	for _, arg := range args {
		ast.Inspect(arg, func(n ast.Node) bool {
			if err != nil {
				return false
			}
			a, ok := n.(*ast.TypeAssertExpr)
			if !ok {
				return true
			}
			slot, ok := ast.Unparen(a.X).(*ast.IndexExpr)
			if ok {
				idx, literal := byteLiteral(slot.Index)
				kind := identName(a.Type)
				if literal && ((idx == 0 && sig.Byte && (kind == "byte" || kind == "uint8")) || (idx == flagIndex && sig.Flag && kind == "bool")) {
					return true
				}
			}
			err = r.fail(a.Pos(), "argument assertion does not match signature for %q", event)
			return false
		})
	}
	return err
}

func (g Guard) at(x uint8, flag bool) bool {
	for _, c := range g {
		if c.Boolean != 0 {
			if (c.Value != 0) != flag {
				return false
			}
		} else if !c.matches(x) {
			return false
		}
	}
	return true
}

func (g Guard) overlap(other Guard) (int, bool) {
	for x := range 256 {
		for _, b := range []bool{false, true} {
			if g.at(uint8(x), b) && other.at(uint8(x), b) {
				return x, true
			}
		}
	}
	return 0, false
}

func (r *reader) signatureMatches(call *ast.CallExpr) error {
	if r.model.Signatures == nil || len(call.Args) == 0 {
		return nil
	}
	trigger, err := r.literal(call.Args[0])
	if err != nil {
		return nil
	} // Let the method parser diagnose non-trigger arguments.
	return r.checkArguments(trigger.value, call.Args[1:])
}
