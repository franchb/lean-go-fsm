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
	rules, err := expandRules(t.Properties)
	if err != nil {
		return err
	}
	d := document{Schema: schema, Table: Table[string, string, string]{Name: t.Name, States: names(t.States), Events: names(t.Events), Actions: names(t.Actions), Initial: string(t.Initial), Startup: names(t.Startup), Properties: rules, Progress: t.Progress, Data: t.Data, Tuples: t.Tuples, Calls: t.Calls, Requests: t.Requests, Parallel: t.Parallel, Hierarchy: t.Hierarchy, StrictCoverage: t.StrictCoverage, InferenceLimit: t.InferenceLimit, FixtureLimit: t.FixtureLimit}}
	d.Executor = t.Executor.declaration()
	for _, r := range t.Rows {
		d.Rows = append(d.Rows, Row[string, string, string]{string(r.Source), string(r.Event), string(r.Target), names(r.Actions)})
	}
	for _, o := range t.Outcomes {
		d.Outcomes = append(d.Outcomes, Outcome[string, string]{string(o.Source), string(o.Event), o.Result})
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
	rules, err := expandRules(d.Properties)
	if err != nil {
		return Table[string, string, string]{}, err
	}
	d.Properties = rules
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
	if err := runCLI(ctx, &b, os.Stdout, "import-go", "-", "-o", modelDir); err != nil {
		return err
	}
	return t.extract(ctx, modelDir, packageDir)
}

func runCLI(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, "lean-go-fsm", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("lean-go-fsm %s: %w", args[0], err)
	}
	return nil
}

func (t Table[S, E, A]) extract(ctx context.Context, modelDir, packageDir string) error {
	return runCLI(ctx, nil, os.Stdout, "gen", filepath.Join(modelDir, "source", t.Module()+".lean"), "-o", packageDir)
}

// GenerateUpgrade generates the candidate with inherited rules and additional
// compatibility proofs. Keep the returned effective table as the next baseline.
func (t Table[S, E, A]) GenerateUpgrade(ctx context.Context, previous Table[S, E, A], modelDir, packageDir string) (Table[S, E, A], error) {
	var zero Table[S, E, A]
	next, err := Upgrade(previous, t)
	if err != nil {
		return zero, err
	}
	if modelDir == "" || packageDir == "" || filepath.Clean(modelDir) == filepath.Clean(packageDir) {
		return zero, fmt.Errorf("expected distinct model and package directories")
	}
	prior, err := os.CreateTemp("", "fsm-prior-*.json")
	if err != nil {
		return zero, err
	}
	defer os.Remove(prior.Name())
	writeErr := previous.Write(prior)
	if err := prior.Close(); err != nil {
		return zero, err
	}
	if writeErr != nil {
		return zero, writeErr
	}
	var input, got, want bytes.Buffer
	if err := t.Write(&input); err != nil {
		return zero, err
	}
	if err := next.Write(&want); err != nil {
		return zero, err
	}
	if err := runCLI(ctx, &input, &got, "upgrade-go", prior.Name(), "-", "-o", modelDir); err != nil {
		return zero, err
	}
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		return zero, fmt.Errorf("CLI and library disagree on effective upgrade")
	}
	if err := next.extract(ctx, modelDir, packageDir); err != nil {
		return zero, err
	}
	return next, nil
}
