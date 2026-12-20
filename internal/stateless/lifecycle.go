package stateless

import (
	"go/ast"

	"slices"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

// A factory can additionally take a single notification sink. Its calls
// become action labels. Never execute arbitrary application callback code.
func (r *reader) readSink(params *ast.FieldList) error {
	if params.NumFields() == 0 {
		return nil
	}
	bad := func() error {
		return r.fail(params.Pos(), "expected a parameterless factory or one notification sink func(string)")
	}
	if params.NumFields() != 1 || len(params.List[0].Names) != 1 {
		return bad()
	}
	name := params.List[0].Names[0].Name
	f, ok := params.List[0].Type.(*ast.FuncType)
	if !ok || f.Params.NumFields() != 1 || identName(f.Params.List[0].Type) != "string" || f.Results.NumFields() != 0 ||
		name == "_" || name == r.Package || name == "nil" || name == r.ImportName("context", "context") {
		return bad()
	}
	r.sink = name
	r.predeclared["string"] = f.Params.List[0].Pos()
	return nil
}

// Notification keeps the public trigger separate from internal guarded routes.
// A nil trigger runs unconditionally. An empty string is a valid filter.
type Notification struct {
	Trigger *string
	Action  string
}

func emitMatching(dst []string, hooks []Notification, trigger string) []string {
	for _, hook := range hooks {
		if hook.Trigger == nil || *hook.Trigger == trigger {
			dst = append(dst, hook.Action)
		}
	}
	return dst
}

func (r *reader) lifecycle(owner string, method *ast.Ident, call *ast.CallExpr) error {
	var trigger *string
	argsList := call.Args
	if method.Name == "OnEntryFrom" || method.Name == "OnExitWith" {
		if len(argsList) != 2 {
			return r.fail(method.Pos(), "expected a literal trigger and one callback")
		}
		name, err := r.literal(argsList[0])
		if err != nil {
			return err
		}
		trigger = &name.value
		argsList = argsList[1:]
	}
	if r.sink == "" || len(argsList) != 1 || call.Ellipsis.IsValid() {
		return r.fail(method.Pos(), "unsupported configuration method %s: expected a factory notification sink and one inline callback", method.Name)
	}
	actions, err := r.notifications(argsList[0])
	if err != nil {
		return err
	}
	callbacks := r.model.Entries
	if method.Name == "OnExit" || method.Name == "OnExitWith" {
		callbacks = r.model.Exits
	}
	for _, label := range actions {
		callbacks[owner] = append(callbacks[owner], Notification{trigger, label})
	}
	return nil
}

// localAction distinguishes a re-entry to the declaring node from an
// internal action that retains the active leaf.
func (r *reader) localAction(owner string, method *ast.Ident, call *ast.CallExpr) error {
	pos := method.Pos()
	if len(call.Args) == 0 || call.Ellipsis.IsValid() {
		return r.fail(pos, "expected a literal trigger for %s", method.Name)
	}
	event, err := r.literal(call.Args[0])
	if err != nil {
		return err
	}
	guards := call.Args[1:]
	var actions []string
	var target *string
	if method.Name == "PermitReentry" {
		target = &owner
		r.targets = append(r.targets, label{owner, pos})
	} else {
		if r.sink == "" || len(guards) == 0 {
			return r.fail(pos, "expected InternalTransition(trigger, notification[, guards...])")
		}
		actions, err = r.notifications(guards[0])
		if err != nil {
			return err
		}
		guards = guards[1:]
	}
	if err = r.declare(owner, event.value, target, nil, pos, guards); err != nil {
		return err
	}
	decl := &r.model.Declarations[len(r.model.Declarations)-1]
	decl.Reentry, decl.Internal = target != nil, actions
	return nil
}

func (r *reader) notifications(arg ast.Expr) ([]string, error) {
	f, ok := ast.Unparen(arg).(*ast.FuncLit)
	if !ok || f.Type.Params.NumFields() != 2 || len(f.Type.Params.List) != 2 || f.Type.Results.NumFields() != 1 {
		return nil, r.fail(arg.Pos(), "expected func(context.Context, ...any) error")
	}
	if err := r.validateNotification(f); err != nil {
		return nil, err
	}
	body := f.Body.List
	var actions []string
	for _, stmt := range body[:len(body)-1] {
		label, err := r.notification(stmt)
		if err != nil {
			return nil, err
		}
		actions = append(actions, label)
	}
	return actions, nil
}

func (r *reader) validateNotification(f *ast.FuncLit) error {
	ctx, args := f.Type.Params.List[0], f.Type.Params.List[1]
	tail, ok := args.Type.(*ast.Ellipsis)
	result := f.Type.Results.List[0]
	if !gofactory.Selected(ctx.Type, r.ImportName("context", "context"), "Context") || !ok || identName(tail.Elt) != "any" ||
		identName(result.Type) != "error" || len(result.Names) != 0 || len(f.Body.List) < 2 {
		return r.fail(f.Pos(), "expected notification calls followed by return nil")
	}
	for _, field := range f.Type.Params.List {
		for _, name := range field.Names {
			if name.Name == r.sink || name.Name == "nil" {
				return r.fail(name.Pos(), "shadowed notification identifier %s", name.Name)
			}
		}
	}
	r.predeclared["error"] = result.Pos()
	r.predeclared["any"] = tail.Pos()
	body := f.Body.List
	ret, ok := body[len(body)-1].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 || identName(ret.Results[0]) != "nil" {
		return r.fail(f.Pos(), "notification callback must return nil")
	}
	r.predeclared["nil"] = ret.Pos()
	if _, shadow := r.configs["nil"]; r.machine == "nil" || shadow {
		return r.fail(ret.Pos(), "shadowed nil")
	}
	return nil
}

func (r *reader) notification(stmt ast.Stmt) (string, error) {
	expr, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return "", r.fail(stmt.Pos(), "expected a literal notification")
	}
	call, ok := expr.X.(*ast.CallExpr)
	if !ok || identName(call.Fun) != r.sink || len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return "", r.fail(stmt.Pos(), "expected %s with one literal notification", r.sink)
	}
	label, err := r.literal(call.Args[0])
	if err != nil {
		return "", err
	}
	if r.model.Entries == nil {
		r.model.Entries = make(map[string][]Notification)
		r.model.Exits = make(map[string][]Notification)
		r.model.Emissions = make(map[Row][]string)
	}
	if !slices.Contains(r.model.Actions, label.value) {
		r.model.Actions = append(r.model.Actions, label.value)
	}
	return label.value, nil
}

func (r *reader) ancestors(node string) []string {
	var path []string
	for ok := true; ok; node, ok = r.parent[node] {
		path = append(path, node)
	}
	return path
}

func (r *reader) addRow(row Row, path []string, d Declaration, route Route) {
	r.model.Rows = append(r.model.Rows, row)
	if len(d.Internal) > 0 {
		r.model.Emissions[row] = slices.Clone(d.Internal)
		return
	}
	if route.Target == nil || len(r.model.Actions) == 0 {
		return
	}
	target := *route.Target
	reenter := d.Reentry || d.Selector != nil && row.Source == target
	if row.Source == target && !reenter {
		return
	}
	var actions []string
	// Exit to the declared destination, before following its initial children.
	shared := r.ancestors(target)
	for _, owner := range path {
		if slices.Contains(shared, owner) && !(reenter && owner == target) {
			break
		}
		actions = emitMatching(actions, r.model.Exits[owner], d.Event)
	}
	entering := r.ancestors(row.Target)
	if reenter {
		entering = entering[:slices.Index(entering, target)+1]
	}
	slices.Reverse(entering)
	for _, owner := range entering {
		if reenter || owner == row.Source || !slices.Contains(path, owner) {
			actions = emitMatching(actions, r.model.Entries[owner], d.Event)
		}
	}
	r.model.Emissions[row] = actions
}
