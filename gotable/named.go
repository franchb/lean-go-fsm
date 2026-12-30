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

func exportedField(label string) string { return strings.ToUpper(label[:1]) + label[1:] }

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
		id := exportedField(label)
		if used[id] {
			return nil, fmt.Errorf("ambiguous Go identifier %q", id)
		}
		used[id] = true
		names[i] = id
	}
	return names, nil
}

type namedConfig struct {
	Label, Kind string
	Values      []uint64
}

type namedBinding struct {
	Action    string
	Phase     Phase
	Source    CaptureSource
	Arguments []GuardArgument
}

type namedAPI struct {
	Package, Path, Type   string
	Fields                []string
	Kinds                 []string
	Names                 map[string]string
	FieldNames, Arguments []string
	Inputs                []Tuple[string, uint64]
	Configs               []namedConfig
	Bindings              []namedBinding
}

// WriteNamed writes a companion Go package for this chart's generated
// machine. The import path names the package produced by Table.Generate.
// Inputs use the underlying unsigned width of D, including for named types.
// With Bindings the companion also stages and delivers typed effects.
func (c TupleChart[S, E, A, D]) WriteNamed(w io.Writer, pkg, path string) error {
	t, err := c.Table()
	if err != nil {
		return err
	}
	spec := t.Tuples
	api := namedAPI{Package: pkg, Path: path, Type: reflect.TypeFor[D]().Kind().String(),
		FieldNames: spec.Fields, Inputs: spec.Inputs}
	for _, s := range spec.Configs {
		api.Configs = append(api.Configs, namedConfig{s.Label(), s.Kind, s.Values})
	}
	for _, b := range spec.Bindings {
		api.Bindings = append(api.Bindings, namedBinding{Action: b.Action, Phase: b.Phase, Source: b.Source})
	}
	return api.write(w)
}

func (api namedAPI) write(w io.Writer) error {
	if err := companionNames(api.Package, api.Path); err != nil {
		return err
	}
	fields, err := exportedNames(api.FieldNames, "TupleInput")
	if err != nil {
		return err
	}
	api.Fields = fields
	api.Names = map[string]string{}
	for _, v := range api.Inputs {
		if _, ok := api.Names[v.Kind]; !ok {
			api.Names[v.Kind] = ""
			api.Kinds = append(api.Kinds, v.Kind)
		}
	}
	reserved := []string{"Input", "Fields", "Encode", "Decode", "Inspect", "Dispatch", "ErrDomain"}
	if len(api.Bindings) != 0 {
		reserved = append(reserved, "Stage", "EffectPlan", "LocalHandlers", "ExternalHandlers",
			"StageCommand", "CommandRequest", "CommandProposal")
	}
	if len(api.Arguments) > 0 {
		reserved = append(reserved, "Arguments")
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

var namedTemplate = template.Must(template.New("named").Funcs(template.FuncMap{"ctor": gofactory.Constructor, "field": exportedField}).Parse(namedSource + namedExecutorSource))
