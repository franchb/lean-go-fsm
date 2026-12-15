package gotable

import (
	"errors"
	"testing"

	"github.com/franchb/lean-go-fsm/temporal"
)

func TestProgress(t *testing.T) {
	type R = Row[string, string, string]
	table := Table[string, string, string]{Name: "Progress", Initial: "a", States: []string{"a", "b", "c", "unused"}, Events: []string{"start", "finish", "wait", "skip"}, Rows: []R{{"a", "start", "b", nil}, {"b", "finish", "c", nil}, {"a", "skip", "c", nil}}}
	table.Progress = []ProgressRule{Within(0, "a"), Within(2, "c"), Eventually("c")}
	results, err := table.ProgressCertificates()
	if err != nil || results[0].Bound != 0 || results[1].Bound != 2 || results[2].Bound != 2 || results[2].Ranks[3].Reachable {
		t.Fatal(results, err)
	}
	for _, tc := range []struct {
		rule    ProgressRule
		rows    []R
		problem temporal.Problem
	}{
		{Within(1, "c"), table.Rows, temporal.Bound},
		{Eventually("c"), table.Rows[:1], temporal.DeadEnd},
		{Eventually("c"), append(table.Rows, R{"b", "wait", "b", nil}), temporal.Cycle},
		{Within(20, "c"), append(table.Rows, R{"b", "wait", "b", nil}), temporal.Cycle},
	} {
		bad := table
		bad.Rows = tc.rows
		bad.Progress = []ProgressRule{tc.rule}
		_, err := bad.Check()
		var v *ProgressError
		if !errors.As(err, &v) || v.Problem != tc.problem || len(v.States) != len(v.Events)+1 {
			t.Fatal(tc.problem, err)
		}
		ref, _ := bad.Compile()
		for i, e := range v.Events {
			dst, _, ok := ref.Step(v.States[i], e)
			if !ok || dst != v.States[i+1] {
				t.Fatal(v)
			}
		}
	}
	for _, rule := range []ProgressRule{Eventually("unknown"), Within(3, "a", "a"), Eventually[string]()} {
		table.Progress = []ProgressRule{rule}
		if _, err := table.Check(); err == nil {
			t.Fatal("invalid goals", rule)
		}
	}
}
