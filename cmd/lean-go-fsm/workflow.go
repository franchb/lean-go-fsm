package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/template"
)

//go:embed workflow.go.tmpl
var workflowSource string

type commandVariant struct {
	Name  string
	Types []string
}

type payloadField struct{ Name, Type string }
type workflowAPI struct {
	Path     string
	Variants []commandVariant
	Fields   []payloadField
	Start    bool
}

func workflowScalar(name string) bool {
	switch name {
	case "bool", "uint8", "uint16", "uint32", "uint64":
		return true
	}
	return false
}

func inputVariant(f *ast.FuncDecl) (commandVariant, error) {
	v := commandVariant{Name: strings.TrimPrefix(f.Name.Name, "Input")}
	if v.Name == "" || v.Name == f.Name.Name {
		return v, fmt.Errorf("unsupported input constructor %s", f.Name.Name)
	}
	for _, field := range f.Type.Params.List {
		id, ok := field.Type.(*ast.Ident)
		if !ok || !workflowScalar(id.Name) || len(field.Names) == 0 {
			return v, fmt.Errorf("unsupported argument to %s", f.Name.Name)
		}
		for range field.Names {
			v.Types = append(v.Types, id.Name)
		}
	}
	return v, nil
}

func (api *workflowAPI) inspectTypes(file *ast.File) error {
	data, kind := false, false
	for _, decl := range file.Decls {
		group, ok := decl.(*ast.GenDecl)
		if !ok || group.Tok != token.TYPE {
			continue
		}
		for _, spec := range group.Specs {
			t := spec.(*ast.TypeSpec)
			if t.Name.Name != "Data" && t.Name.Name != "Effect" {
				continue
			}
			s, ok := t.Type.(*ast.StructType)
			if !ok {
				return fmt.Errorf("workflow needs struct %s", t.Name)
			}
			effect := t.Name.Name == "Effect"
			data = data || !effect
			for _, field := range s.Fields.List {
				if len(field.Names) != 1 || !field.Names[0].IsExported() {
					return fmt.Errorf("unsupported %s field", t.Name)
				}
				name := field.Names[0].Name
				id, ok := field.Type.(*ast.Ident)
				if !ok {
					return fmt.Errorf("unsupported %s.%s", t.Name, name)
				}
				if effect && name == "Kind" && id.Name == "Action" {
					kind = true
					continue
				}
				typ := id.Name
				if effect && typ == "Data" {
					typ = "machine.Data"
				} else if !workflowScalar(typ) {
					return fmt.Errorf("unsupported %s.%s type %s", t.Name, name, typ)
				}
				if effect {
					api.Fields = append(api.Fields, payloadField{name, typ})
				}
			}
		}
	}
	if !data || !kind {
		return fmt.Errorf("workflow needs Data and Effect.Kind of type Action")
	}
	return nil
}

func hasStateSnapshots(file *ast.File) bool {
	methods := make(map[string]bool)
	for _, decl := range file.Decls {
		f, ok := decl.(*ast.FuncDecl)
		if !ok || f.Recv == nil {
			continue
		}
		switch types.ExprString(f.Recv.List[0].Type) {
		case "State", "*State":
			methods[f.Name.Name] = true
		}
	}
	return methods["MarshalJSON"] && methods["UnmarshalJSON"]
}

func readWorkflowAPI(dir string) (workflowAPI, error) {
	var api workflowAPI
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, "step.go"), nil, 0)
	if err != nil {
		return api, err
	}
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err == nil && strings.HasSuffix(path, "/internal/native") {
			api.Path = strings.TrimSuffix(path, "/internal/native")
		}
	}
	ops := make(map[string]bool)
	for _, decl := range file.Decls {
		f, ok := decl.(*ast.FuncDecl)
		if !ok || f.Recv != nil {
			continue
		}
		ops[f.Name.Name] = true
		if f.Type.Results.NumFields() != 1 {
			continue
		}
		if r, ok := f.Type.Results.List[0].Type.(*ast.Ident); ok && r.Name == "Input" {
			v, err := inputVariant(f)
			if err != nil {
				return api, err
			}
			api.Variants = append(api.Variants, v)
		}
	}
	api.Start = ops["StartEffects"]
	if api.Path == "" || !ops["ExplainInput"] || len(api.Variants) == 0 || (!api.Start && (!ops["Initial"] || ops["Start"])) {
		return api, fmt.Errorf("workflow needs a generated machine with input constructors, ExplainInput and Initial or StartEffects")
	}
	if !hasStateSnapshots(file) {
		return api, fmt.Errorf("workflow needs State JSON snapshots, regenerate the machine without --snapshot=none")
	}
	err = api.readTypes(dir)
	return api, err
}

func (api *workflowAPI) readTypes(dir string) error {
	native, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, "internal", "native", "types.go"), nil, 0)
	if err != nil {
		return err
	}
	return api.inspectTypes(native)
}

func generateWorkflow(dir, dest string) error {
	api, err := readWorkflowAPI(dir)
	if err != nil {
		return err
	}
	var source bytes.Buffer
	if err := template.Must(template.New("workflow").Parse(workflowSource)).Execute(&source, api); err != nil {
		return err
	}
	code, err := format.Source(source.Bytes())
	if err != nil {
		return err
	}
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".workflow-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := os.WriteFile(filepath.Join(stage, "adapter.go"), code, 0644); err != nil {
		return err
	}
	return publishGenerated(stage, dest)
}
