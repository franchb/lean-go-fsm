// Package looplab reads literal event tables without running the Go package.
package looplab

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strconv"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

type Row struct{ Source, Event, Target string }

type Table struct {
	Module, Initial string
	States, Events  []string
	Rows            []Row
	Hooks           []Hook
	Effects         []string
	Reasons         []string
	AsyncOwners     []string
	Pending         []PendingRow
}

// Parse reads a literal factory with an optional func(string) notification sink.
func Parse(filename, factory string) (Table, error) {
	f, err := gofactory.Read(filename, factory, "github.com/looplab/fsm", "fsm")
	if err != nil {
		return Table{}, err
	}
	table, err := parseFactory(f.Decl, f.Package, f.ImportName("context", "context"), f.ImportName("errors", "errors"))
	if err != nil {
		return Table{}, fmt.Errorf("%s: %s: %w", f.Files.Position(f.Decl.Pos()), factory, err)
	}
	if len(table.Reasons) > 0 {
		uses := map[string]token.Pos{"bool": f.Decl.Pos()}
		if f.Decl.Type.Params.NumFields() > 0 {
			uses["string"] = f.Decl.Type.Params.Pos()
		}
		if err := f.CheckPredeclaredNames(uses); err != nil {
			return Table{}, err
		}
	}
	return table, nil
}

func parseFactory(f *ast.FuncDecl, pkg, contextPkg, errorsPkg string) (Table, error) {
	sink, err := notificationSink(f.Type.Params)
	if err != nil {
		return Table{}, err
	}
	if f.Type.TypeParams != nil || f.Type.Results.NumFields() != 1 ||
		f.Body == nil || len(f.Body.List) != 1 {
		return Table{}, fmt.Errorf("expected a factory with a single return")
	}
	result := f.Type.Results.List[0]
	ptr, ok := result.Type.(*ast.StarExpr)
	if !ok || !gofactory.Selected(ptr.X, pkg, "FSM") || len(result.Names) != 0 {
		return Table{}, fmt.Errorf("expected an unnamed *%s.FSM result", pkg)
	}
	ret, ok := f.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return Table{}, fmt.Errorf("expected return %s.NewFSM(...)", pkg)
	}
	call, ok := ret.Results[0].(*ast.CallExpr)
	if !ok || !gofactory.Selected(call.Fun, pkg, "NewFSM") || len(call.Args) != 3 || call.Ellipsis.IsValid() {
		return Table{}, fmt.Errorf("expected a direct %s.NewFSM(initial, events, callbacks) call", pkg)
	}
	callbacks, ok := call.Args[2].(*ast.CompositeLit)
	if !ok || !gofactory.Selected(callbacks.Type, pkg, "Callbacks") {
		return Table{}, fmt.Errorf("expected empty %s.Callbacks{} for a callback-free table", pkg)
	}
	initial, err := literal(call.Args[0])
	if err != nil {
		return Table{}, fmt.Errorf("initial state: %w", err)
	}
	if !gofactory.PlainIdentifier.MatchString(f.Name.Name) {
		return Table{}, fmt.Errorf("factory name must be an ASCII identifier beginning with a letter")
	}
	table, err := parseEvents(call.Args[1], pkg, Table{Module: "Looplab" + f.Name.Name, Initial: initial})
	if err != nil {
		return Table{}, err
	}
	if err := table.readHooks(callbacks, sink, pkg, contextPkg, errorsPkg); err != nil {
		return Table{}, err
	}
	err = table.expandAsync()
	return table, err
}

func parseEvents(expr ast.Expr, pkg string, table Table) (Table, error) {
	events, ok := expr.(*ast.CompositeLit)
	if !ok || !gofactory.Selected(events.Type, pkg, "Events") || len(events.Elts) == 0 {
		return Table{}, fmt.Errorf("expected a nonempty %s.Events literal", pkg)
	}
	seen := make(map[[2]string]bool)
	table.States = []string{table.Initial}
	for i, expr := range events.Elts {
		rows, err := eventRows(expr, pkg)
		if err != nil {
			return Table{}, fmt.Errorf("event declaration %d: %w", i+1, err)
		}
		table.Events = append(table.Events, rows[0].Event)
		for _, row := range rows {
			key := [2]string{row.Source, row.Event}
			if seen[key] {
				return Table{}, fmt.Errorf("duplicate transition for %q on %q", row.Source, row.Event)
			}
			seen[key] = true
			table.States = append(table.States, row.Source, row.Target)
			table.Rows = append(table.Rows, row)
		}
	}
	slices.Sort(table.States)
	table.States = slices.Compact(table.States)
	slices.Sort(table.Events)
	table.Events = slices.Compact(table.Events)
	return table, nil
}

func literal(expr ast.Expr) (string, error) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", fmt.Errorf("expected a string literal")
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil || !gofactory.PlainIdentifier.MatchString(value) {
		return "", fmt.Errorf("expected a literal matching %s, got %s", gofactory.PlainIdentifier, lit.Value)
	}
	return value, nil
}

func eventFields(expr ast.Expr, pkg string) (map[string]ast.Expr, error) {
	event, ok := expr.(*ast.CompositeLit)
	if !ok || (event.Type != nil && !gofactory.Selected(event.Type, pkg, "EventDesc")) {
		return nil, fmt.Errorf("expected a literal EventDesc")
	}
	fields := make(map[string]ast.Expr)
	for _, item := range event.Elts {
		field, ok := item.(*ast.KeyValueExpr)
		if !ok {
			return nil, fmt.Errorf("use keyed Name, Src and Dst fields")
		}
		key, ok := field.Key.(*ast.Ident)
		if !ok || (key.Name != "Name" && key.Name != "Src" && key.Name != "Dst") || fields[key.Name] != nil {
			return nil, fmt.Errorf("unknown or duplicate EventDesc field")
		}
		fields[key.Name] = field.Value
	}
	return fields, nil
}

func eventRows(expr ast.Expr, pkg string) ([]Row, error) {
	fields, err := eventFields(expr, pkg)
	if err != nil {
		return nil, err
	}
	name, err := literal(fields["Name"])
	if err != nil {
		return nil, fmt.Errorf("Name: %w", err)
	}
	dst, err := literal(fields["Dst"])
	if err != nil {
		return nil, fmt.Errorf("Dst: %w", err)
	}
	src, ok := fields["Src"].(*ast.CompositeLit)
	if !ok || len(src.Elts) == 0 {
		return nil, fmt.Errorf("Src must be a nonempty []string literal")
	}
	array, ok := src.Type.(*ast.ArrayType)
	if !ok || array.Len != nil || !isString(array.Elt) {
		return nil, fmt.Errorf("Src must have type []string")
	}
	var rows []Row
	for _, value := range src.Elts {
		source, err := literal(value)
		if err != nil {
			return nil, fmt.Errorf("Src: %w", err)
		}
		rows = append(rows, Row{source, name, dst})
	}
	return rows, nil
}

func isString(expr ast.Expr) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == "string"
}
