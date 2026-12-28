package gotable

import (
	"bytes"
	_ "embed"
	"fmt"
	"go/format"
	"go/token"
	"io"
	"reflect"
	"strings"
	"text/template"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

//go:embed named.go.tmpl
var namedSource string

//go:embed named_executor.go.tmpl
var namedExecutorSource string

func exportedNames(labels []string, reserved ...string) ([]string, error) {
	names := make([]string, len(labels))
	used := make(map[string]bool)
	for _, id := range reserved {
		used[id] = true
	}
	for i, label := range labels {
		if !validName.MatchString(label) {
			return nil, fmt.Errorf("expected an ASCII identifier, got %q", label)
		}
		id := strings.ToUpper(label[:1]) + label[1:]
		if used[id] {
			return nil, fmt.Errorf("ambiguous Go identifier %q", id)
		}
		used[id] = true
		names[i] = id
	}
	return names, nil
}

type namedAPI struct {
	Package, Path, Type string
	Fields              []string
	Kinds               []string
	Names               map[string]string
	Spec                *TupleSpec
}

// WriteNamed writes a companion Go package for this chart's generated
// machine. The import path names the package produced by Table.Generate.
// Inputs use the underlying unsigned width of D, including for named types.
// With Bindings the companion also stages and delivers typed effects.
func (c TupleChart[S, E, A, D]) WriteNamed(w io.Writer, pkg, path string) error {
	if err := companionNames(pkg, path); err != nil {
		return err
	}
	t, err := c.Table()
	if err != nil {
		return err
	}
	spec := t.Tuples
	fields, err := exportedNames(spec.Fields, "TupleInput")
	if err != nil {
		return err
	}
	api := namedAPI{Package: pkg, Path: path, Type: reflect.TypeFor[D]().Kind().String(), Fields: fields, Names: map[string]string{}, Spec: spec}
	for _, v := range spec.Inputs {
		if _, ok := api.Names[v.Kind]; !ok {
			api.Names[v.Kind] = ""
			api.Kinds = append(api.Kinds, v.Kind)
		}
	}
	reserved := []string{"Input", "Fields", "Encode", "Decode", "Inspect", "Dispatch", "ErrDomain"}
	if len(spec.Bindings) != 0 {
		reserved = append(reserved, "Stage", "EffectPlan", "LocalHandlers", "ExternalHandlers",
			"StageCommand", "CommandRequest", "CommandProposal")
	}
	ids, err := exportedNames(api.Kinds, reserved...)
	if err != nil {
		return err
	}
	for i, id := range ids {
		api.Names[api.Kinds[i]] = id
	}
	return writeCompanion(w, namedTemplate, api)
}

func companionNames(pkg, path string) error {
	if !token.IsIdentifier(pkg) || pkg == "_" || path == "" || strings.ContainsAny(path, " \n\t\\\"") {
		return fmt.Errorf("invalid package or import path")
	}
	return nil
}
func writeCompanion(w io.Writer, tmpl *template.Template, data any) error {
	var b bytes.Buffer
	if err := tmpl.Execute(&b, data); err != nil {
		return err
	}
	src, err := format.Source(b.Bytes())
	if err != nil {
		return err
	}
	_, err = w.Write(src)
	return err
}

var namedTemplate = template.Must(template.New("named").Funcs(template.FuncMap{"ctor": gofactory.Constructor}).Parse(namedSource + namedExecutorSource))
