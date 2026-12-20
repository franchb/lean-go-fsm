package gotable

import (
	"bytes"
	"errors"
	"testing"
)

func TestRepeatCannotExtend(t *testing.T) {
	type row = Row[string, string, string]
	table := Table[string, string, string]{Name: "Requests", Initial: "a", States: []string{"a", "b", "c", "d"}, Events: []string{"ask", "reply", "miss"},
		Rows:     []row{{"a", "ask", "b", nil}, {"b", "ask", "c", nil}, {"c", "reply", "d", nil}},
		Progress: []ProgressRule{After("ask", Within(2, "d")), Eventually("d"), After("reply", Within(0, "d"))}}
	var b, source bytes.Buffer
	if err := table.WriteMonitor(&source, "audit"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(source.Bytes(), []byte("NewProgressMonitor")) {
		t.Fatal("missing constructor")
	}
	if err := table.Write(&b); err != nil {
		t.Fatal(err)
	}
	m, err := StartProgressMonitor(b.String(), "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Status()[1].Pending || m.Status()[1].Bounded || m.Status()[0].Pending {
		t.Fatal(m.Status())
	}
	for i, o := range []Observation{{"ask", true, "b", nil}, {"miss", false, "b", nil}, {"ask", true, "c", nil}, {"reply", true, "d", nil}} {
		if err = m.Observe(o); err != nil {
			t.Fatal(err)
		}
		raw, err := m.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		m, err = RestoreProgressMonitor(b.String(), raw)
		if err != nil {
			t.Fatal(err)
		}
		status := m.Status()
		if status[0].Remaining != []uint{2, 2, 1, 0}[i] || status[0].Pending != (i < 3) || status[1].Pending != (i < 3) || status[2].Pending {
			t.Fatal(i, status)
		}
		if _, err = RestoreProgressMonitor(b.String(), raw[:len(raw)-1]); !errors.Is(err, ErrCheckpoint) {
			t.Fatal(err)
		}
	}
}
