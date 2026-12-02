package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"strings"
)

// Native constructor functions are declared in types.go. Follow payload types
// so callers can construct named records and sum values through the public API.
func writeConstructors(api *bytes.Buffer, file *ast.File, typed bool) ([]string, error) {
	exports := []string{"State", "Event", "Action"}
	if typed {
		exports = append(exports, "Input", "Data")
	}
	type factory struct {
		name, result          string
		parameters, arguments []string
	}
	var factories []factory
	for index := 0; index < len(exports); index++ {
		name := exports[index]
		if name != "State" {
			fmt.Fprintf(api, "type %s = native.%s\n", name, name)
		}
		for _, decl := range file.Decls {
			f, ok := decl.(*ast.FuncDecl)
			if !ok || f.Recv != nil || !f.Name.IsExported() || f.Type.Results.NumFields() != 1 {
				continue
			}
			ret, ok := f.Type.Results.List[0].Type.(*ast.Ident)
			if !ok || ret.Name != name {
				continue
			}
			create := factory{name: f.Name.Name, result: name}
			for _, param := range f.Type.Params.List {
				t, ok := param.Type.(*ast.Ident)
				if !ok {
					return nil, fmt.Errorf("unsupported native constructor parameter in %s", f.Name.Name)
				}
				if types.Universe.Lookup(t.Name) == nil && !slices.Contains(exports, t.Name) {
					exports = append(exports, t.Name)
				}
				for _, id := range param.Names {
					create.parameters = append(create.parameters, id.Name+" "+t.Name)
					arg := id.Name
					if t.Name == "State" {
						arg += ".stateValue"
					}
					create.arguments = append(create.arguments, arg)
				}
			}
			factories = append(factories, create)
		}
	}
	var states []string
	for _, f := range factories {
		result := fmt.Sprintf("native.%s(%s)", f.name, strings.Join(f.arguments, ", "))
		if f.result == "State" {
			if len(f.arguments) != 0 {
				return nil, fmt.Errorf("state %s has fields; place workflow data in Data", f.name)
			}
			states = append(states, f.name)
			result = "State{" + result + "}"
		}
		fmt.Fprintf(api, "func %s(%s) %s { return %s }\n", f.name, strings.Join(f.parameters, ", "), f.result, result)
	}
	return states, nil
}
