package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"text/template"

	"github.com/franchb/lean-go-fsm/gotable"
)

var goTableTemplates = template.Must(template.New("gotable").Funcs(template.FuncMap{
	"ctor": statelessConstructor, "quote": leanString, "labelBytes": leanLabelBytes,
}).ParseFS(importFiles, "gotable/*.tmpl"))

type checkedTable struct {
	RegionPaths []gotable.Reachability
	gotable.Table[string, string, string]
	Previous       *gotable.Table[string, string, string]
	Safety         []gotable.Certificate
	ProgressProofs []gotable.ProgressCertificate
	Coverage       *gotable.CoverageReport
	Inference      *gotable.Inference
	Fixtures       *gotable.MonitorSuite
	Failure        *gotable.Violation
}

func (t checkedTable) HasInternalGuards() bool {
	if t.Hierarchy != nil && t.Hierarchy.Guards != nil {
		for _, h := range t.Hierarchy.Guards.Rules {
			if h.Internal {
				return true
			}
		}
	}
	return false
}

type outcomeDomain struct {
	Labels      []string
	HasRefusals bool
}

func (t checkedTable) OutcomeDomain() outcomeDomain {
	var names []string
	seen := map[string]bool{}
	for _, o := range t.Outcomes {
		if !seen[o.Result] {
			names = append(names, o.Result)
			seen[o.Result] = true
		}
	}
	return outcomeDomain{Labels: names, HasRefusals: len(t.Rows) < len(t.States)*len(t.Events)}
}

func importGo(path, dest string) error       { return writeGoModel(path, dest, nil) }
func counterexample(path, dest string) error { return writeGoModel(path, dest, os.Stdout) }

func writeGoModel(path, dest string, witness io.Writer) error {
	t, err := readDeclaration(path)
	if err != nil {
		return err
	}
	return publishTable(t, dest, witness, nil)
}

func upgradeGo(prior, next, dest string) error {
	old, err := readDeclaration(prior)
	if err != nil {
		return err
	}
	candidate, err := readDeclaration(next)
	if err != nil {
		return err
	}
	effective, err := gotable.Upgrade(old, candidate)
	if err != nil {
		return err
	}
	if err := publishTable(effective, dest, nil, &old); err != nil {
		return err
	}
	return effective.Write(os.Stdout)
}

func publishTable(t gotable.Table[string, string, string], dest string, witness io.Writer, old *gotable.Table[string, string, string]) error {
	certs, err := t.Check()
	if witness != nil {
		var v *gotable.Violation
		if err == nil {
			return fmt.Errorf("no failing safety property")
		}
		if !errors.As(err, &v) {
			return err
		}
		if err := writeImport(dest, t.Module(), goTableTemplates, checkedTable{Table: t, Failure: v}); err != nil {
			return err
		}
		return json.NewEncoder(witness).Encode(v)
	}
	if err != nil {
		return err
	}
	progress, err := t.ProgressCertificates()
	if err != nil {
		return err
	}
	model := checkedTable{Table: t, Previous: old, Safety: certs, ProgressProofs: progress}
	if err := model.addCertificates(); err != nil {
		return err
	}
	return writeImport(dest, t.Module(), goTableTemplates, model)
}

func (model *checkedTable) addCertificates() error {
	t, old := model.Table, model.Previous
	var err error
	if old != nil && t.InferenceLimit > 0 && len(t.Properties) > len(old.Properties) {
		model.Inference, err = gotable.InferMemory(*old, t)
		if err != nil {
			return err
		}
	}
	if t.FixtureLimit != 0 {
		suite, err := t.MonitorFixtures()
		if err != nil {
			return err
		}
		model.Fixtures = &suite
	}
	return model.addPaths()
}

func (model *checkedTable) addPaths() error {
	t := model.Table
	reachable := t.Parallel != nil && t.Parallel.ReachableLimit > 0
	if t.StrictCoverage || reachable {
		report, err := t.Coverage()
		if err != nil {
			return err
		}
		if t.StrictCoverage {
			model.Coverage = &report
		}
		if reachable {
			model.RegionPaths = report.States
		}
	}
	return nil
}

func readDeclaration(path string) (gotable.Table[string, string, string], error) {
	if path == "-" {
		return gotable.Read(os.Stdin)
	}
	file, err := os.Open(path)
	if err != nil {
		return gotable.Table[string, string, string]{}, err
	}
	defer file.Close()
	return gotable.Read(file)
}

func isCoverage(args []string) bool {
	return len(args) >= 2 && args[0] == "coverage" && (len(args) == 2 || len(args) == 3 && args[1] == "--strict")
}

func reportCoverage(path string, strict bool, out io.Writer) error {
	t, err := readDeclaration(path)
	if err != nil {
		return err
	}
	report, err := t.Coverage()
	if err != nil {
		return err
	}
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if strict || t.StrictCoverage {
		return report.RequireAll()
	}
	return nil
}

type effectPlan struct {
	Startup []string
	Name    string
	Rows    []gotable.Row[string, string, string]
	Default bool
	ByEvent bool
}

// EffectPlans preserves occurrences in each validated prefix and suffix.
// The independent contract checks their concatenation against stepResult.
func (t checkedTable) EffectPlans() []effectPlan {
	phases := make(map[string]gotable.Phase)
	for _, p := range t.Executor.Phases {
		phases[p.Action] = p.Phase
	}
	plans := []effectPlan{{Name: "transactionalActions"}, {Name: "externalActions"}}
	for i, phase := range []gotable.Phase{gotable.Transactional, gotable.AfterCommit} {
		plans[i].Startup = phaseActions(t.Startup, phases, phase)
		for _, r := range t.Rows {
			actions := phaseActions(r.Actions, phases, phase)
			if len(actions) > 0 {
				r.Actions = actions
				plans[i].Rows = append(plans[i].Rows, r)
			}
		}
		plans[i].Default = len(plans[i].Rows) < len(t.States)*len(t.Events)
		plans[i].groupEvents(len(t.States))
	}
	return plans
}

func phaseActions(actions []string, phases map[string]gotable.Phase, phase gotable.Phase) []string {
	var result []string
	for _, a := range actions {
		if phases[a] == phase {
			result = append(result, a)
		}
	}
	return result
}

// Match only on the event when all states emit the same list. Otherwise
// Lean can optimize away the state discriminator inside a multi-pattern
// match and leave a decision tree the native validator cannot replay.
func (p *effectPlan) groupEvents(states int) {
	if states < 2 || len(p.Rows) == 0 {
		return
	}
	var rows []gotable.Row[string, string, string]
	first := make(map[string][]string)
	for _, r := range p.Rows {
		if a, ok := first[r.Event]; ok {
			if !slices.Equal(a, r.Actions) {
				return
			}
			continue
		}
		first[r.Event] = r.Actions
		rows = append(rows, r)
	}
	// Declaration validation has already ruled out duplicate keys.
	if len(p.Rows) == len(rows)*states {
		p.Rows, p.ByEvent = rows, true
	}
}
