package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"strings"
)

// Match names via the extracted UTF-8 projection, so escaped and non-ASCII
// labels keep their original identity. A one-variant sum can be a record.
func writeTriggerBinder(api *bytes.Buffer, file *ast.File) error {
	api.WriteString(`
// TriggerName recovers the original public trigger.
func TriggerName(input Input)string{
 var label []byte
 for rest:=native.TriggerName(input);!rest.IsNil();{
 b,next,_:=rest.AsCons()
 label=append(label,b)
 rest=next
 }
 return string(label)
}

// BindTrigger validates dynamic inputs before dispatch. Use the generated
// Input constructors when argument types are already known.
func BindTrigger(name string,args ...any)(Input,bool){
 switch name{
`)
	count := 0
	var record *ast.StructType
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				if t, ok := spec.(*ast.TypeSpec); ok && t.Name.Name == "Input" {
					record, _ = t.Type.(*ast.StructType)
				}
			}
		case *ast.FuncDecl:
			if d.Recv != nil || !d.Name.IsExported() || d.Type.Results.NumFields() != 1 {
				continue
			}
			typ, ok := d.Type.Results.List[0].Type.(*ast.Ident)
			if !ok || typ.Name != "Input" {
				continue
			}
			if err := bindCase(api, d.Name.Name, d.Type.Params); err != nil {
				return err
			}
			count++
		}
	}
	if count == 0 {
		if record == nil {
			return fmt.Errorf("cannot bind native trigger inputs")
		}
		if err := bindCase(api, "", record.Fields); err != nil {
			return err
		}
	}
	api.WriteString("}\nvar invalid Input\nreturn invalid,false\n}\n")
	return nil
}

func bindCase(api *bytes.Buffer, ctor string, fields *ast.FieldList) error {
	var types, zeros, args, checks []string
	for _, field := range fields.List {
		id, ok := field.Type.(*ast.Ident)
		if !ok || id.Name != "uint8" && id.Name != "bool" {
			return fmt.Errorf("unexpected trigger parameter for %s", ctor)
		}
		for _, name := range field.Names {
			n := len(types)
			zero := "0"
			if id.Name == "bool" {
				zero = "false"
			}
			arg := fmt.Sprintf("a%d", n)
			if ctor == "" {
				if !name.IsExported() {
					return fmt.Errorf("inaccessible single-trigger field")
				}
				arg = name.Name + ":" + arg
				zero = name.Name + ":" + zero
			}
			types = append(types, id.Name)
			zeros = append(zeros, zero)
			args = append(args, arg)
			checks = append(checks, fmt.Sprintf("ok%d", n))
		}
	}
	construct := func(values []string) string {
		if ctor == "" {
			return "Input{" + strings.Join(values, ",") + "}"
		}
		return ctor + "(" + strings.Join(values, ",") + ")"
	}
	fmt.Fprintf(api, "case TriggerName(%s):\n if len(args)!=%d{break}\n", construct(zeros), len(args))
	for i, t := range types {
		fmt.Fprintf(api, "a%d,ok%d:=args[%d].(%s)\n", i, i, i, t)
	}
	if len(checks) > 0 {
		fmt.Fprintf(api, "if !(%s){break}\n", strings.Join(checks, "&&"))
	}
	fmt.Fprintf(api, "return %s,true\n", construct(args))
	return nil
}

func writeOperations(api *bytes.Buffer, types *ast.File, roots map[string]bool) error {
	if roots["triggerName"] && roots["stepTrigger"] {
		if err := writeTriggerBinder(api, types); err != nil {
			return err
		}
	}
	return operationsTemplate.Execute(api, roots)
}
