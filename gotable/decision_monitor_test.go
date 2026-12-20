package gotable

import (
	"bytes"
	"errors"
	"testing"
)

func TestStrictReply(t *testing.T) {
	tab := Table[string, string, string]{Name: "Gate", States: []string{"a"}, Initial: "a", Events: []string{"do", "skip"}, Rows: []Transition{{Source: "a", Event: "do", Target: "a"}}, Outcomes: []Outcome[string, string]{{"a", "do", "NoReply"}}, Properties: []Property{Absorbing("a")}, Progress: []ProgressRule{Within(0, "a")}, FixtureLimit: 1}
	var b bytes.Buffer
	if err := tab.Write(&b); err != nil {
		t.Fatal(err)
	}
	monitor, err := StartProgressMonitor(b.String(), "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	obs := ObservedDecision{Observation: Observation{Event: "skip", State: "a"}, Result: "NoReply"}
	if err = monitor.ObserveDecision(obs); !errors.Is(err, ErrDiverged) {
		t.Fatal(err)
	}
	obs.Result = ""
	if err = monitor.ObserveDecision(obs); err != nil {
		t.Fatal(err)
	}
	suite, err := tab.MonitorFixtures()
	if err != nil {
		t.Fatal(err)
	}
	if err = suite.Check(func([]string, string) (Memory, Observation, Memory, error) {
		return Memory{}, Observation{}, Memory{}, nil
	}); err == nil {
		t.Fatal("v1 bypass")
	}
	transport := errors.New("lost response")
	if err = suite.CheckDecisions(func([]string, string) (Memory, ObservedDecision, Memory, error) {
		return Memory{}, ObservedDecision{}, Memory{}, transport
	}); !errors.Is(err, transport) {
		t.Fatal(err)
	}
}
