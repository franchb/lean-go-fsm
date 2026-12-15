package gotable

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestMonitorCheckpoints(t *testing.T) {
	tab := Table[string, string, string]{Name: "Gate", States: []string{"off", "on"}, Initial: "off", Events: []string{"grant", "use", "revoke"}, Actions: []string{"emit"},
		Rows:       []Row[string, string, string]{{"off", "grant", "on", nil}, {"on", "use", "off", []string{"emit"}}, {"on", "revoke", "off", nil}},
		Properties: []Property{Consumes("emit", "grant", "revoke")}}
	var b bytes.Buffer
	if err := tab.Write(&b); err != nil {
		t.Fatal(err)
	}
	decl := b.String()
	if _, err := StartMonitor(decl, "on", nil); !errors.Is(err, ErrDiverged) {
		t.Fatal(err)
	}
	m, err := StartMonitor(decl, "off", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []Observation{{"grant", false, "off", nil}, {"miss", false, "off", nil}, {"use", false, "off", []string{"emit"}}, {"grant", true, "off", nil}} {
		if err := m.Observe(o); !errors.Is(err, ErrDiverged) {
			t.Fatal(o, err)
		}
	}
	if err := m.Observe(Observation{"grant", true, "on", nil}); err != nil {
		t.Fatal(err)
	}
	raw, err := m.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	var snap snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	snap.Data.Flags[0] = false
	snap.Digest = snap.Data.checksum()
	invalid, _ := json.Marshal(snap)
	for _, data := range [][]byte{invalid, append(raw, 'x'), nil} {
		if _, err := RestoreMonitor(decl, data); !errors.Is(err, ErrCheckpoint) {
			t.Fatal(string(data), err)
		}
	}
	tab.Name = "Other"
	b.Reset()
	if err := tab.Write(&b); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreMonitor(b.String(), raw); !errors.Is(err, ErrCheckpoint) {
		t.Fatal(err)
	}
	resumed, err := RestoreMonitor(decl, raw)
	if err != nil {
		t.Fatal(err)
	}
	if err = resumed.Observe(Observation{"revoke", true, "off", []string{"emit"}}); !errors.Is(err, ErrProperty) {
		t.Fatal(err)
	}
	if err = resumed.Observe(Observation{"use", true, "off", []string{"emit"}}); err != nil {
		t.Fatal(err)
	}
	if err := tab.WriteMonitor(&b, "package"); err == nil {
		t.Fatal("keyword")
	}
	tab.Properties = nil
	if err := tab.WriteMonitor(&b, "audit"); err == nil {
		t.Fatal("empty monitor")
	}
}
