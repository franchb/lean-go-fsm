package main

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"strings"
	"text/template"

	"github.com/franchb/lean-go-fsm/gotable"
)

// A native declaration already has a module and Lean constructor names. The
// table here is only an intermediate for phase validation and plan generation.
type leanExecutorModel struct {
	checkedTable
	Module string
}

// Imported tables compare receipts with the original Go rows. For an FSM
// authored in Lean, the original specification is the machine's own step.
func (checkedTable) FromLean() bool      { return false }
func (leanExecutorModel) FromLean() bool { return true }

var leanExecutorIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (m *leanExecutorModel) load(t modelTable, phases []byte) error {
	if err := t.Validate(); err != nil {
		return err
	}
	m.Module = t.Machine
	for part := range strings.SplitSeq(t.Machine, ".") {
		if !leanExecutorIdent.MatchString(part) {
			return fmt.Errorf("invalid Lean module %q", t.Machine)
		}
		m.Name = part
		if strings.HasPrefix(part, "_") {
			m.Name = "Lean" + part
		}
	}
	// Resolve each qualified ID exactly once. Only bare DSL constructors may
	// appear in the generated pattern matches, including unused actions.
	short := make(map[string]string)
	for _, group := range []struct {
		kind string
		ids  []string
		dest *[]string
	}{
		{"State", t.States, &m.States},
		{"Event", t.Events, &m.Events},
		{"Action", t.Actions, &m.Actions},
	} {
		for _, id := range group.ids {
			name := strings.TrimPrefix(id, t.Machine+"."+group.kind+".")
			if !leanExecutorIdent.MatchString(name) {
				return fmt.Errorf("invalid Lean %s constructor %q", group.kind, id)
			}
			short[id] = name
			*group.dest = append(*group.dest, name)
		}
	}
	m.Initial = short[t.Initial]
	for _, row := range t.Transitions {
		r := gotable.Row[string, string, string]{
			Source: short[row.Source], Event: short[row.Event], Target: short[row.Target],
		}
		for _, a := range row.Actions {
			r.Actions = append(r.Actions, short[a])
		}
		m.Rows = append(m.Rows, r)
	}

	m.Executor = new(gotable.Executor[string])
	if err := json.Unmarshal(phases, m.Executor, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("executor phases: %w", err)
	}
	_, err := m.Compile()
	return err
}

func renderLeanExecutor(table modelTable, phases []byte) (source, contract, proofs []byte, err error) {
	var model leanExecutorModel
	if err := model.load(table, phases); err != nil {
		return nil, nil, nil, err
	}
	// Leave the Go importer's label escaping intact for all other renders.
	tmpl, err := goTableTemplates.Clone()
	if err != nil {
		return nil, nil, nil, err
	}
	tmpl.Funcs(template.FuncMap{"ctor": func(name string) string { return name }})
	var out [3]bytes.Buffer
	for i, name := range []string{"executor-source", "lean-executor-contract", "lean-executor-proofs"} {
		if err := tmpl.ExecuteTemplate(&out[i], name, model); err != nil {
			return nil, nil, nil, err
		}
	}
	return out[0].Bytes(), out[1].Bytes(), out[2].Bytes(), nil
}
