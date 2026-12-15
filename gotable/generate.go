package gotable

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

const schema = "lean-go-fsm/go-table/v1"

type document struct {
	Schema string `json:"schema"`
	Table[string, string, string]
}

func names[T ~string](xs []T) []string {
	out := make([]string, len(xs))
	for i, v := range xs {
		out[i] = string(v)
	}
	return out
}

// Write writes a validated declarative document. Convert named constants to
// strings first so application-defined JSON methods cannot rewrite labels.
func (t Table[S, E, A]) Write(w io.Writer) error {
	if _, err := t.Compile(); err != nil {
		return err
	}
	d := document{Schema: schema, Table: Table[string, string, string]{Name: t.Name, States: names(t.States), Events: names(t.Events), Actions: names(t.Actions), Initial: string(t.Initial), Startup: names(t.Startup), Properties: t.Properties, Progress: t.Progress, Hierarchy: t.Hierarchy, StrictCoverage: t.StrictCoverage}}
	for _, r := range t.Rows {
		d.Rows = append(d.Rows, Row[string, string, string]{string(r.Source), string(r.Event), string(r.Target), names(r.Actions)})
	}
	return json.NewEncoder(w).Encode(d)
}

// Read checks a document produced by Write before importing it into Lean.
func Read(r io.Reader) (Table[string, string, string], error) {
	var d document
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return Table[string, string, string]{}, err
	}
	if d.Schema != schema || dec.Decode(new(any)) != io.EOF {
		return Table[string, string, string]{}, fmt.Errorf("expected one %s document", schema)
	}
	if _, err := d.Compile(); err != nil {
		return Table[string, string, string]{}, err
	}
	if err := restoreLayout(&d.Table); err != nil {
		return Table[string, string, string]{}, err
	}
	return d.Table, nil
}

// Module is the Lean module name used for a validated declaration.
func (t Table[S, E, A]) Module() string { return "Go" + t.Name }

// Generate invokes lean-go-fsm on PATH. Existing outputs must be identical.
// Keep the handwritten declaration and generator outside the output trees.
func (t Table[S, E, A]) Generate(ctx context.Context, modelDir, packageDir string) error {
	if _, err := t.Check(); err != nil {
		return err
	}
	var b bytes.Buffer
	if err := t.Write(&b); err != nil {
		return err
	}
	if modelDir == "" || packageDir == "" || filepath.Clean(modelDir) == filepath.Clean(packageDir) {
		return fmt.Errorf("expected distinct model and package directories")
	}
	run := func(stdin io.Reader, args ...string) error {
		cmd := exec.CommandContext(ctx, "lean-go-fsm", args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("lean-go-fsm %s: %w", args[0], err)
		}
		return nil
	}
	if err := run(&b, "import-go", "-", "-o", modelDir); err != nil {
		return err
	}
	return run(nil, "gen", filepath.Join(modelDir, "source", t.Module()+".lean"), "-o", packageDir)
}
