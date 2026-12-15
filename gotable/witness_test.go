package gotable

import (
	"errors"
	"testing"
)

func TestShortestWitness(t *testing.T) {
	type row = Row[string, string, string]
	table := Table[string, string, string]{Name: "Routes", Initial: "s", States: []string{"s", "a", "b"}, Events: []string{"loop", "long", "short", "tie", "finish", "pay"}, Actions: []string{"emit"},
		Rows:       []row{{"s", "loop", "s", nil}, {"s", "long", "a", nil}, {"a", "long", "b", nil}, {"s", "short", "b", nil}, {"s", "tie", "b", nil}, {"b", "finish", "s", []string{"emit"}}},
		Properties: []Property{RequiresBefore("emit", "pay")}}
	_, err := table.Check()
	var v *Violation
	if !errors.As(err, &v) || len(v.Trace) != 2 || v.Trace[0].Event != "short" || v.Trace[1].Event != "finish" {
		t.Fatal(v, err)
	}
	if err := v.Replay("s", nil, func(string) (string, []string, bool, error) { return "s", nil, true, nil }); err == nil {
		t.Fatal("ignored replay mismatch")
	}
	table.Startup = []string{"emit"}
	_, err = table.Check()
	if !errors.As(err, &v) || len(v.Trace) != 0 || v.Replay("s", []string{"emit"}, nil) != nil {
		t.Fatal(v, err)
	}
}
