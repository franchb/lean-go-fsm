package gotable

import (
	"errors"
	"testing"
)

func TestBoundaryBeforeActions(t *testing.T) {
	tab := Table[string, string, string]{Name: "Test", Initial: "live", States: []string{"live"}, Events: []string{"again", "miss"}, Actions: []string{"send"}, Startup: []string{"send"},
		Rows:       []Row[string, string, string]{{"live", "again", "live", []string{"send"}}},
		Properties: []Property{PerCycle("again", AtMostOnce("send"))}}
	if _, err := tab.Check(); err != nil {
		t.Fatal(err)
	}
	tab.Properties = append(tab.Properties, AtMostOnce("send"))
	var bad *Violation
	if _, err := tab.Check(); !errors.As(err, &bad) || bad.Rule.Reset != "" {
		t.Fatal(err)
	}
	for _, rule := range []Property{PerCycle("missing", AtMostOnce("send")), PerCycle("again"), PerCycle("again", PerCycle("miss", AtMostOnce("send")))} {
		tab.Properties = []Property{rule}
		if _, err := tab.Check(); err == nil {
			t.Fatal("invalid scope", rule)
		}
	}
}
