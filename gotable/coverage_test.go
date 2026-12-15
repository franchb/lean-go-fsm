package gotable

import (
	"errors"
	"slices"
	"testing"
)

func TestCoverageReport(t *testing.T) {
	t0 := Table[string, string, string]{Name: "Coverage", States: []string{"a", "b", "lost"}, Initial: "a",
		Events: []string{"go", "noop", "missing"}, Actions: []string{"init", "ok", "never"}, Startup: []string{"init"},
		Rows:       []Row[string, string, string]{{"a", "go", "b", []string{"ok"}}, {"b", "noop", "b", nil}, {"lost", "missing", "lost", []string{"never"}}},
		Properties: []Property{RequiresBefore("never", "missing")}}
	if _, err := t0.Check(); err != nil {
		t.Fatal("non-strict rule", err)
	}
	report, err := t0.Coverage()
	if err != nil || len(report.Vacuous) != 2 || report.States[2].Reachable || report.Events[2].Reachable || report.Actions[2].Reachable {
		t.Fatal(report, err)
	}
	if !report.Actions[0].Reachable || len(report.Actions[0].Events) > 0 || !slices.Equal(report.Events[1].Events, []string{"go", "noop"}) {
		t.Fatal(report)
	}
	t0.StrictCoverage = true
	if _, err := t0.Check(); !errors.Is(err, ErrUncovered) {
		t.Fatal(err)
	}
}
