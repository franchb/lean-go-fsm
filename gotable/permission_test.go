package gotable

import (
	"errors"
	"testing"
)

func TestConsumes(t *testing.T) {
	p := Consumes("send", "grant", "revoke")
	var have bool
	for i, step := range []struct {
		event              string
		actions            []string
		allowed, available bool
	}{
		{"", []string{"send"}, false, false},
		{"grant", []string{"send"}, false, false},
		{"grant", nil, true, true},
		{"grant", nil, true, true},
		{"use", []string{"other", "send"}, true, false},
		{"use", []string{"send"}, false, false},
		{"grant", nil, true, true},
		{"grant", []string{"send"}, true, true},
		{"use", []string{"send", "send"}, false, false},
		{"grant", nil, true, true},
		{"revoke", []string{"send"}, false, false},
		{"grant", nil, true, true},
		{"revoke", nil, true, false},
		{"use", []string{"send"}, false, false},
	} {
		next, ok := advance(p, have, step.event, step.actions)
		if ok != step.allowed || next != step.available {
			t.Fatalf("%d: available %t, allowed %t", i, next, ok)
		}
		have = next
	}
}

func TestPermissionUpgrade(t *testing.T) {
	type row = Row[string, string, string]
	m := Table[string, string, string]{Name: "Gate", Initial: "off", States: []string{"off", "on"}, Events: []string{"grant", "send", "revoke"}, Actions: []string{"emit"},
		Rows:       []row{{"off", "grant", "on", nil}, {"on", "send", "off", []string{"emit"}}},
		Properties: []Property{Consumes("emit", "grant", "revoke")}}
	c, err := m.Coverage()
	if err != nil || len(c.Vacuous) != 1 || c.Vacuous[0].Missing != "revoke" {
		t.Fatal(c, err)
	}
	next := m
	next.Properties = nil
	next.Events = append(next.Events, "retry")
	next.Rows = append(next.Rows, row{"off", "retry", "off", []string{"emit"}})
	var bad *Violation
	if _, err := Upgrade(m, next); !errors.As(err, &bad) || bad.Rule.Kind != "consumes" {
		t.Fatal(err)
	}
	for _, p := range []Property{Consumes("emit", "grant", "grant"), Consumes("emit", "absent", "revoke"), Consumes("emit", "grant", "absent"), {Kind: "at-most-once", Action: "emit", Revoke: "revoke"}} {
		m.Properties = []Property{p}
		if _, err := m.Check(); err == nil {
			t.Fatal("accepted", p)
		}
	}
}
