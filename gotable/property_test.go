package gotable

import (
	"errors"
	"testing"
)

func TestStrictlyEarlierAcceptedEvent(t *testing.T) {
	type R = Row[string, string, string]
	table := Table[string, string, string]{Name: "Policy", States: []string{"s", "t"}, Initial: "s", Events: []string{"ack", "send"}, Actions: []string{"emit"},
		Rows:       []R{{"s", "ack", "t", nil}, {"t", "send", "s", []string{"emit"}}},
		Properties: []Property{RequiresBefore("emit", "ack")}}
	if _, err := table.Check(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []Property{RequiresBefore("emit", "send"), NeverAfter("emit", "ack"), RequiresBefore("other", "ack"), NeverAfter("emit", "missing"), {Kind: "unknown"}} {
		bad := table
		bad.Properties = []Property{p}
		if _, err := bad.Check(); err == nil {
			t.Fatal("accepted", p)
		}
	}
	table.Startup = []string{"emit"}
	if _, err := table.Check(); err == nil {
		t.Fatal("unguarded startup")
	}
}

func TestDistinctMonitorVisits(t *testing.T) {
	x := Table[string, string, string]{Name: "Cycle", States: []string{"s"}, Initial: "s", Events: []string{"stop", "send"}, Actions: []string{"emit"},
		Rows: []Row[string, string, string]{{"s", "stop", "s", nil}, {"s", "send", "s", []string{"emit"}}}, Properties: []Property{NeverAfter("emit", "stop")}}
	if _, err := x.Check(); err == nil {
		t.Fatal("forgot earlier stop on a silent self-loop")
	}
	x.Rows = x.Rows[1:]
	if _, err := x.Check(); err != nil {
		t.Fatal("refused stop counted", err)
	}
}

func TestActionOrdering(t *testing.T) {
	type row = Row[string, string, string]
	table := Table[string, string, string]{Name: "Refund", Initial: "s", States: []string{"s"}, Events: []string{"cancel"}, Actions: []string{"release", "refund"}, Rows: []row{{"s", "cancel", "s", []string{"release", "refund"}}}, Properties: []Property{ActionBefore("release", "refund")}}
	if _, err := table.Check(); err != nil {
		t.Fatal(err)
	}
	table.Rows[0].Actions = []string{"refund", "release"}
	if _, err := table.Check(); err == nil {
		t.Fatal("accepted reversed order")
	}
	table.Startup = []string{"release"}
	if _, err := table.Check(); err != nil {
		t.Fatal(err)
	}
	table.Startup = []string{"refund", "release"}
	if _, err := table.Check(); err == nil {
		t.Fatal("reversed startup allowed")
	}
	table.Startup = nil
	table.Properties = []Property{AtMostOnce("refund")}
	if _, err := table.Check(); err == nil {
		t.Fatal("second visit was ignored")
	}
	table.Rows[0].Actions = []string{"refund", "refund"}
	_, err := table.Check()
	var v *Violation
	if !errors.As(err, &v) || len(v.Trace) != 1 {
		t.Fatal("within-batch duplicate missed", err)
	}
	table.Startup = []string{"refund", "refund"}
	_, err = table.Check()
	if !errors.As(err, &v) || len(v.Trace) != 0 {
		t.Fatal(err)
	}
}
