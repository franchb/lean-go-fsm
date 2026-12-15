package gotable

import (
	"bytes"
	"errors"
	"slices"
	"testing"
)

func TestMigrationChecks(t *testing.T) {
	type row = Row[string, string, string]
	base := Table[string, string, string]{Name: "Gate", States: []string{"one"}, Initial: "one", Actions: []string{"send"}, Events: []string{"pay", "cancel"},
		Rows: []row{{"one", "pay", "one", nil}, {"one", "cancel", "one", nil}}, Properties: []Property{Consumes("send", "pay", "cancel"), RequiresBefore("send", "pay")}}
	encode := func(tab Table[string, string, string]) string {
		var b bytes.Buffer
		if err := tab.Write(&b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	old := encode(base)
	m, err := StartMonitor(old, "one", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Replay([]Observation{{"pay", true, "one", nil}, {"cancel", true, "one", nil}}); err != nil {
		t.Fatal(err)
	}
	raw, err := m.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	candidate := base
	candidate.Properties = slices.Clone(base.Properties)
	slices.Reverse(candidate.Properties)
	migrated, err := MigrateMonitor(old, encode(candidate), raw)
	if err != nil || !slices.Equal(migrated.saved.Flags, []bool{true, false}) {
		t.Fatal(err)
	}
	candidate.Properties = append(candidate.Properties, AtMostOnce("send"))
	if _, err = MigrateMonitor(old, encode(candidate), raw); !errors.Is(err, ErrReplayRequired) {
		t.Fatal(err)
	}
	candidate = base
	candidate.Rows = base.Rows[:1]
	if _, err = MigrateMonitor(old, encode(candidate), raw); !errors.Is(err, ErrIncompatible) {
		t.Fatal(err)
	}
	if _, err = MigrateMonitor(old, old, raw[:len(raw)-1]); !errors.Is(err, ErrCheckpoint) {
		t.Fatal(err)
	}
}
