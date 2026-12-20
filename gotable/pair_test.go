package gotable

import (
	"bytes"
	"errors"
	"testing"
)

func testDocument(t *testing.T, tab Table[string, string, string]) string {
	t.Helper()
	var buf bytes.Buffer
	if err := tab.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestMigrateProgressOnly(t *testing.T) {
	type row = Row[string, string, string]
	tab := Table[string, string, string]{Name: "Check", Initial: "a", States: []string{"a", "b", "end"}, Events: []string{"ask", "reply"},
		Rows: []row{{"a", "ask", "b", nil}, {"b", "reply", "end", nil}}, Progress: []ProgressRule{After("ask", Within(1, "end"))}}
	encode := func() string { return testDocument(t, tab) }
	old := encode()
	m, err := StartProgressMonitor(old, "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Observe(Observation{"ask", true, "b", nil}); err != nil {
		t.Fatal(err)
	}
	raw, err := m.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	tab.Events = append(tab.Events, "cancel")
	tab.Rows = append(tab.Rows, row{"b", "cancel", "end", nil})
	next, err := MigrateProgressMonitor(old, encode(), raw)
	if err != nil || next.Status()[0].Remaining != 1 {
		t.Fatal(err)
	}
	tab.Progress = append(tab.Progress, Eventually("end"))
	if _, err = MigrateProgressMonitor(old, encode(), raw); !errors.Is(err, ErrReplayRequired) {
		t.Fatal(err)
	}
	if _, err = MigrateProgressMonitor(old, old, raw[:3]); !errors.Is(err, ErrCheckpoint) {
		t.Fatal(err)
	}
}
