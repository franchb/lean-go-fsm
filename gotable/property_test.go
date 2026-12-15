package gotable

import "testing"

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
