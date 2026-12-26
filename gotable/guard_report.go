package gotable

import (
	_ "embed"
	"fmt"

	"io"

	"text/template"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

// GuardCheck records a one-based declaration index and all fields whose
// comparisons failed. A matching rule has no failed fields.
type GuardCheck struct {
	Rule   int
	Failed []string
}

// GuardReport includes visits in leaf-first order. Selected is zero for
// a missing match. A matching refusal is selected and stops lookup.
type GuardReport struct {
	State, Event string
	Visited      []string
	Checks       []GuardCheck
	Selected     int
	Disposition  string
}

const (
	GuardHandled   = "handled"
	GuardRefused   = "refused"
	GuardUnmatched = "unmatched"
)

func (d *GuardLayout) explain(c Configuration, input Tuple[string, uint64], path []string) GuardReport {
	r := GuardReport{State: c.Label, Event: input.Label(), Disposition: GuardUnmatched}
	for i := len(path) - 1; i >= 0; i-- {
		node := path[i]
		r.Visited = append(r.Visited, node)
		for j, h := range d.Rules {
			if h.Source != node || h.Event != input.Kind {
				continue
			}
			test := GuardCheck{Rule: j + 1}
			for k, op := range h.When {
				if !op.accepts(input.Values[k], c.Data[k]) {
					test.Failed = append(test.Failed, d.Fields[k])
				}
			}
			r.Checks = append(r.Checks, test)
			if len(test.Failed) == 0 {
				r.Selected = test.Rule
				r.Disposition = GuardHandled
				if h.Refuse {
					r.Disposition = GuardRefused
				}
			}
		}
		if r.Selected != 0 {
			break
		}
	}
	return r
}

// GuardReports enumerates the diagnostic rows used by the Lean contract.
// It applies to an unmodified result of GuardedChart.Flatten or Read.
func (t Table[S, E, A]) GuardReports() ([]GuardReport, error) {
	l := t.Hierarchy
	if l == nil || l.Guards == nil {
		return nil, fmt.Errorf("guarded hierarchy required")
	}
	guards := l.Guards
	for _, r := range guards.Rules {
		if len(r.When) != len(guards.Fields) {
			return nil, fmt.Errorf("inconsistent comparison count")
		}
	}
	var reports []GuardReport
	for _, c := range l.Configs {
		for _, e := range guards.Inputs {
			if len(e.Values) != len(guards.Fields) || len(c.Data) != len(guards.Fields) {
				return nil, fmt.Errorf("inconsistent guard tuple width")
			}
			reports = append(reports, guards.explain(c, e, l.Paths[c.Leaf]))
		}
	}
	return reports, nil
}

//go:embed guard_report.go.tmpl
var traceSource string

var traceTemplate = template.Must(template.New("trace").Funcs(template.FuncMap{"ctor": gofactory.Constructor}).Parse(traceSource))

// WriteGuardTrace emits an optional companion package with a pure Explain
// operation. Use the import path of the generated machine for the same chart.
func (c GuardedChart[S, E, A, D]) WriteGuardTrace(w io.Writer, pkg, path string) error {
	if err := companionNames(pkg, path); err != nil {
		return err
	}
	t, err := c.Flatten()
	if err != nil {
		return err
	}
	reports, err := t.GuardReports()
	if err != nil {
		return err
	}

	data := struct {
		Pkg, Path string
		Rows      []GuardReport
	}{pkg, path, reports}
	return writeCompanion(w, traceTemplate, data)
}
