// Package stateless reads literal qmuntal/stateless hierarchies without executing Go code.
package stateless

import (
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

type Parent struct{ Child, Parent string }
type InitialChild struct{ Owner, Child string }
type Declaration struct {
	Internal      []string
	Source, Event string
	Guard         Guard
	Selector      *Selector
	Routes        []Route
	Reentry       bool
}

// Each literal return has its own route, including repeated destinations.
type Route struct {
	ID     int
	Target *string // nil for Ignore; the empty string is a valid destination
}
type Row struct{ Source, Event, Target string }
type Leaf struct {
	Name string
	Path []string // leaf first
}

type Hierarchy struct {
	Signatures       map[string]Signature
	Module, Initial  string
	Nodes, Events    []string
	Leaves           []Leaf
	Parents          []Parent
	InitialChildren  []InitialChild
	Declarations     []Declaration
	Rows             []Row
	Guarded, Dynamic bool
	Dispatch         []Dispatch
	Actions          []string
	Entries, Exits   map[string][]Notification
	Emissions        map[Row][]string
}

// A dispatch splits the byte domain into consecutive intervals. Each interval
// ends just below Limit; the last limit is 256.
type Dispatch struct {
	WhenTrue    []Interval
	Leaf, Event string
	Intervals   []Interval
}

type Interval struct {
	Limit int
	Route int // route ID, or -1 when the entire path refuses
}

type key struct{ state, event string }

type reader struct {
	*gofactory.Factory
	machine         string
	sink            string
	configs         map[string]string
	nodes           map[string]bool
	events          map[string]bool
	parent          map[string]string
	local           map[key][]int
	predeclared     map[string]token.Pos
	startup         label
	initialChild    map[string]label
	targets         []label
	selectorTargets []label
	nextRoute       int
	model           Hierarchy
}

type label struct {
	value string
	pos   token.Pos
}

func Parse(filename, factory string) (Hierarchy, error) {
	f, err := gofactory.Read(filename, factory, "github.com/qmuntal/stateless", "stateless")
	if err != nil {
		return Hierarchy{}, err
	}
	r := reader{Factory: f, configs: map[string]string{}, nodes: map[string]bool{}, events: map[string]bool{},
		parent: map[string]string{}, initialChild: map[string]label{}, local: map[key][]int{}, predeclared: map[string]token.Pos{}}
	if err := r.readFactory(); err != nil {
		return Hierarchy{}, err
	}
	if err := f.CheckPredeclaredNames(r.predeclared); err != nil {
		return Hierarchy{}, err
	}
	if err := r.flatten(); err != nil {
		return Hierarchy{}, err
	}
	return r.model, nil
}

func (r *reader) fail(pos token.Pos, message string, args ...any) error {
	return fmt.Errorf("%s: %s: %s", r.Files.Position(pos), r.Decl.Name.Name, fmt.Sprintf(message, args...))
}

func (r *reader) literal(expr ast.Expr) (label, error) {
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		s, err := strconv.Unquote(lit.Value)
		if err == nil && utf8.ValidString(s) {
			return label{s, expr.Pos()}, nil
		}
	}
	return label{}, r.fail(expr.Pos(), "expected a literal UTF-8 string label")
}

func binding(stmt ast.Stmt) (string, *ast.CallExpr, bool) {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return "", nil, false
	}
	id, ok := assign.Lhs[0].(*ast.Ident)
	call, isCall := assign.Rhs[0].(*ast.CallExpr)
	if !ok || id.Name == "_" || !isCall {
		return "", nil, false
	}
	return id.Name, call, true
}

func (r *reader) readFactory() error {
	f := r.Decl
	if err := r.readSink(f.Type.Params); err != nil {
		return err
	}
	if f.Type.TypeParams != nil || f.Type.Results.NumFields() != 1 ||
		f.Body == nil || len(f.Body.List) < 2 {
		return r.fail(f.Pos(), "expected a parameterless factory that constructs and returns a StateMachine")
	}
	out := f.Type.Results.List[0]
	ptr, ok := out.Type.(*ast.StarExpr)
	if !ok || len(out.Names) != 0 || !gofactory.Selected(ptr.X, r.Package, "StateMachine") {
		return r.fail(out.Pos(), "expected an unnamed *%s.StateMachine result", r.Package)
	}
	stmts := f.Body.List
	name, call, ok := binding(stmts[0])
	if !ok || name == r.sink || !gofactory.Selected(call.Fun, r.Package, "NewStateMachine") || len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return r.fail(stmts[0].Pos(), "expected machine := %s.NewStateMachine(initial)", r.Package)
	}
	initial, err := r.literal(call.Args[0])
	if err != nil {
		return err
	}
	r.machine = name
	if !gofactory.PlainIdentifier.MatchString(f.Name.Name) {
		return r.fail(f.Name.Pos(), "factory name must be an ASCII identifier beginning with a letter")
	}
	r.model.Module = "Stateless" + f.Name.Name
	r.model.Initial = initial.value
	r.nodes[initial.value] = true
	r.startup = initial
	for _, stmt := range stmts[1 : len(stmts)-1] {
		if err := r.statement(stmt); err != nil {
			return err
		}
	}
	ret, ok := stmts[len(stmts)-1].(*ast.ReturnStmt)
	if ok && len(ret.Results) == 1 {
		if id, ok := ret.Results[0].(*ast.Ident); ok && id.Name == name {
			return nil
		}
	}
	return r.fail(stmts[len(stmts)-1].Pos(), "expected return %s", name)
}

func (r *reader) statement(stmt ast.Stmt) error {
	if name, call, ok := binding(stmt); ok {
		if _, exists := r.configs[name]; exists || name == r.machine || name == r.sink {
			return r.fail(stmt.Pos(), "duplicate binding %q", name)
		}
		state, err := r.chain(call)
		if err == nil {
			r.configs[name] = state
		}
		return err
	}
	if expr, ok := stmt.(*ast.ExprStmt); ok {
		if call, ok := expr.X.(*ast.CallExpr); ok {
			if gofactory.Selected(call.Fun, r.machine, "SetTriggerParameters") {
				return r.signature(call)
			}
			_, err := r.chain(call)
			return err
		}
	}
	return r.fail(stmt.Pos(), "expected a literal state configuration")
}

// Visit a fluent chain from its receiver outwards, in Go evaluation order.
func (r *reader) chain(call *ast.CallExpr) (string, error) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", r.fail(call.Pos(), "expected a configuration method call")
	}
	if id, ok := sel.X.(*ast.Ident); ok && id.Name == r.machine {
		if sel.Sel.Name != "Configure" || len(call.Args) != 1 || call.Ellipsis.IsValid() {
			return "", r.fail(sel.Sel.Pos(), "expected Configure(state), got %s", sel.Sel.Name)
		}
		state, err := r.literal(call.Args[0])
		if err != nil {
			return "", err
		}
		r.nodes[state.value] = true
		return state.value, nil
	}
	var owner string
	switch recv := sel.X.(type) {
	case *ast.CallExpr:
		var err error
		owner, err = r.chain(recv)
		if err != nil {
			return "", err
		}
	case *ast.Ident:
		var found bool
		owner, found = r.configs[recv.Name]
		if !found {
			return "", r.fail(recv.Pos(), "unknown configuration receiver %s", recv.Name)
		}
	default:
		return "", r.fail(sel.X.Pos(), "expected a Configure call or its local binding")
	}
	return owner, r.method(owner, sel.Sel, call)
}

func (r *reader) singleLabel(call *ast.CallExpr, method *ast.Ident, signature string) (label, error) {
	if len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return label{}, r.fail(method.Pos(), "expected %s", signature)
	}
	return r.literal(call.Args[0])
}

func (r *reader) setParent(owner, parent string, pos token.Pos) error {
	if _, ok := r.parent[owner]; ok {
		return r.fail(pos, "duplicate parent for %q", owner)
	}
	for n := parent; ; {
		if n == owner {
			return r.fail(pos, "cyclic parent for %q", owner)
		}
		next, ok := r.parent[n]
		if !ok {
			break
		}
		n = next
	}
	r.nodes[parent] = true
	r.parent[owner] = parent
	r.model.Parents = append(r.model.Parents, Parent{owner, parent})
	return nil
}

func (r *reader) method(owner string, method *ast.Ident, call *ast.CallExpr) error {
	if err := r.signatureMatches(call); err != nil {
		return err
	}
	switch method.Name {
	case "InternalTransition", "PermitReentry":
		return r.localAction(owner, method, call)
	case "OnEntry", "OnExit", "OnEntryFrom", "OnExitWith":
		return r.lifecycle(owner, method, call)
	case "SubstateOf":
		parent, err := r.singleLabel(call, method, "SubstateOf(parent)")
		if err != nil {
			return err
		}
		return r.setParent(owner, parent.value, method.Pos())
	case "InitialTransition":
		child, err := r.singleLabel(call, method, "InitialTransition(child)")
		if err != nil {
			return err
		}
		if _, exists := r.initialChild[owner]; exists {
			return r.fail(method.Pos(), "duplicate initial transition for %q", owner)
		}
		r.initialChild[owner] = child
		r.model.InitialChildren = append(r.model.InitialChildren, InitialChild{owner, child.value})
	case "Permit", "Ignore", "PermitDynamic":
		return r.eventMethod(owner, method, call)
	default:
		return r.fail(method.Pos(), "unsupported configuration method %s", method.Name)
	}
	return nil
}

func (r *reader) declare(owner, event string, target *string, selector *Selector, pos token.Pos, args []ast.Expr) error {
	var guard Guard
	for _, arg := range args {
		clauses, err := r.guard(arg)
		if err != nil {
			return err
		}
		guard = append(guard, clauses...)
	}
	k := key{owner, event}
	for _, i := range r.local[k] {
		if x, overlap := guard.overlap(r.model.Declarations[i].Guard); overlap {
			return r.fail(pos, "duplicate declaration for %q on %q at byte %d", owner, event, x)
		}
	}
	r.local[k] = append(r.local[k], len(r.model.Declarations))
	r.events[event] = true
	decl := Declaration{Source: owner, Event: event, Guard: guard, Selector: selector}
	if selector != nil {
		r.model.Dynamic = true
		selector.assignRoutes(r.nextRoute, &decl.Routes)
	} else {
		decl.Routes = []Route{{ID: r.nextRoute, Target: target}}
	}
	r.nextRoute += len(decl.Routes)
	r.model.Guarded = r.model.Guarded || r.model.Dynamic || len(args) != 0
	r.model.Declarations = append(r.model.Declarations, decl)
	return nil
}

// Check defaults after reading all declarations, since SubstateOf may appear later.
// Each validated edge descends the acyclic parent tree. Cache shared suffixes
// so multiple permits to the same composite resolve to the same leaf.
func (r *reader) entryLeaves(composites map[string]bool) (map[string]string, error) {
	if composites[r.startup.value] {
		return nil, r.fail(r.startup.pos, "initial state must be a leaf: %q is a composite", r.startup.value)
	}
	targets := slices.Clone(r.targets)
	for _, target := range r.selectorTargets {
		if !r.nodes[target.value] {
			return nil, r.fail(target.pos, "unknown selector destination %q", target.value)
		}
		targets = append(targets, target)
	}
	for _, edge := range r.model.InitialChildren {
		child := r.initialChild[edge.Owner]
		if p, ok := r.parent[child.value]; !ok || p != edge.Owner {
			return nil, r.fail(child.pos, "initial target %q must be an immediate child of %q", child.value, edge.Owner)
		}
		targets = append(targets, child)
	}
	resolved := make(map[string]string)
	for _, target := range targets {
		if err := r.resolveEntry(target, composites, resolved); err != nil {
			return nil, err
		}
	}
	return resolved, nil
}

func (r *reader) resolveEntry(target label, composites map[string]bool, resolved map[string]string) error {
	n := target.value
	var path []string
	for composites[n] {
		if leaf, ok := resolved[n]; ok {
			n = leaf
			break
		}
		child, ok := r.initialChild[n]
		if !ok {
			return r.fail(target.pos, "cannot enter %q: %q is a composite without an initial child", target.value, n)
		}
		path = append(path, n)
		n = child.value
	}
	resolved[n] = n
	for _, owner := range path {
		resolved[owner] = n
	}
	return nil
}

// Keep the declaration identity when flattening guarded routes. Two handlers
// may have the same destination and still be distinct choices at dispatch.
func (r *reader) addDispatch(path []string, event string, entry map[string]string) {
	leaf := path[0]
	var candidates []int
	for _, owner := range path {
		for _, i := range r.local[key{owner, event}] {
			decl := r.model.Declarations[i]
			for _, route := range decl.Routes {
				dest := leaf
				if route.Target != nil {
					dest = entry[*route.Target]
				}
				if !r.model.Guarded {
					r.addRow(Row{leaf, event, dest}, path, decl, route)
					return
				}
				r.addRow(Row{leaf, fmt.Sprintf("Route%d", route.ID), dest}, path, decl, route)
			}
			candidates = append(candidates, i)
		}
	}
	if r.model.Guarded {
		row := r.routes(leaf, event, candidates)
		r.model.Dispatch = append(r.model.Dispatch, row)
	}
}

// Partition the 256 possible arguments by their nearest eligible declaration.
func (r *reader) partition(candidates []int, flag bool) []Interval {
	var intervals []Interval
	for value := range 256 {
		route := -1
		for _, i := range candidates {
			decl := r.model.Declarations[i]
			if decl.Guard.at(uint8(value), flag) {
				route = decl.Routes[0].ID
				if decl.Selector != nil {
					route = decl.Selector.choose(uint8(value), flag)
				}
				break
			}
		}
		if len(intervals) == 0 || intervals[len(intervals)-1].Route != route {
			intervals = append(intervals, Interval{Route: route})
		}
		intervals[len(intervals)-1].Limit = value + 1
	}
	return intervals
}

func (r *reader) flatten() error {
	composites := map[string]bool{}
	for _, p := range r.parent {
		composites[p] = true
	}
	entry, err := r.entryLeaves(composites)
	if err != nil {
		return err
	}
	if len(r.events) == 0 {
		return r.fail(r.Decl.Pos(), "expected at least one Permit or Ignore to define the event alphabet")
	}
	r.model.Nodes = slices.Sorted(maps.Keys(r.nodes))
	r.model.Events = slices.Sorted(maps.Keys(r.events))
	for name := range r.model.Signatures {
		if !r.events[name] {
			return r.fail(r.Decl.Pos(), "unused trigger signature %q", name)
		}
	}
	for _, n := range r.model.Nodes {
		if composites[n] {
			continue
		}
		path := []string{n}
		for p, ok := r.parent[n]; ok; p, ok = r.parent[p] {
			path = append(path, p)
		}
		r.model.Leaves = append(r.model.Leaves, Leaf{n, path})
		for _, e := range r.model.Events {
			r.addDispatch(path, e, entry)
		}
	}
	return nil
}

func (r *reader) eventMethod(owner string, method *ast.Ident, call *ast.CallExpr) error {
	switch method.Name {
	case "Permit":
		if len(call.Args) < 2 || call.Ellipsis.IsValid() {
			return r.fail(method.Pos(), "expected Permit(trigger, destination[, guards...])")
		}
		event, err := r.literal(call.Args[0])
		if err != nil {
			return err
		}
		target, err := r.literal(call.Args[1])
		if err != nil {
			return err
		}
		if target.value == owner {
			return r.fail(target.pos, "Permit cannot target its declaring state %q", owner)
		}
		r.targets = append(r.targets, target)
		r.nodes[target.value] = true
		return r.declare(owner, event.value, &target.value, nil, method.Pos(), call.Args[2:])
	case "PermitDynamic":
		if len(call.Args) < 2 || call.Ellipsis.IsValid() {
			return r.fail(method.Pos(), "expected PermitDynamic(trigger, selector[, guards...])")
		}
		event, err := r.literal(call.Args[0])
		if err != nil {
			return err
		}
		selector, err := r.selector(call.Args[1])
		if err != nil {
			return err
		}
		return r.declare(owner, event.value, nil, selector, method.Pos(), call.Args[2:])
	case "Ignore":
		if len(call.Args) < 1 || call.Ellipsis.IsValid() {
			return r.fail(method.Pos(), "expected Ignore(trigger[, guards...])")
		}
		event, err := r.literal(call.Args[0])
		if err != nil {
			return err
		}
		return r.declare(owner, event.value, nil, nil, method.Pos(), call.Args[1:])
	}
	return r.fail(method.Pos(), "unsupported event method %s", method.Name)
}

func (r *reader) routes(leaf, event string, candidates []int) Dispatch {
	row := Dispatch{Leaf: leaf, Event: event, Intervals: r.partition(candidates, false)}
	if r.model.Signatures[event].Flag {
		row.WhenTrue = r.partition(candidates, true)
	}
	return row
}
