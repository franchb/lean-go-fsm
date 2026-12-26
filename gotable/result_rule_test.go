package gotable

import (
	"errors"
	"testing"
)

func TestResultQualifier(t *testing.T) {
	tab := Table[string, string, string]{Name: "Queue", Initial: "a", States: []string{"a", "b", "end"}, Events: []string{"ask", "next", "close"}, Actions: []string{"send"},
		Rows:     []Transition{{"a", "ask", "a", nil}, {"a", "next", "b", nil}, {"b", "ask", "end", []string{"send"}}},
		Outcomes: []Outcome[string, string]{{"a", "ask", "wait"}, {"a", "next", "wait"}, {"b", "ask", "ok"}}}
	tab.Progress = []ProgressRule{AfterResult("ask", "ok", Within(0, "end"))}
	if _, err := tab.Check(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "missing", "wait"} {
		tab.Progress = []ProgressRule{AfterResult("ask", name, Within(0, "end"))}
		if _, err := tab.Check(); err == nil {
			t.Fatal(name)
		}
	}
	tab.Progress = nil
	tab.Properties = []Property{RequiresResult("send", "ask", "ok")}
	var bad *Violation
	if _, err := tab.Check(); !errors.As(err, &bad) {
		t.Fatal("grant on same step", err)
	}
	tab.Properties = []Property{ConsumesResult("send", "next", "ok", "close")}
	if _, err := tab.Check(); err == nil || errors.As(err, &bad) {
		t.Fatal("wrong event/result", err)
	}
	tab.Properties = []Property{RequiresResult("send", "next", "wait")}
	if _, err := tab.Check(); err != nil {
		t.Fatal(err)
	}
	tab.Rows = tab.Rows[:2]
	tab.Outcomes = tab.Outcomes[:2]
	tab.Properties = nil
	tab.Progress = []ProgressRule{AfterResult("ask", "wait", Eventually("end"))}
	if _, err := tab.Check(); err == nil {
		t.Fatal("loop passed")
	}
}
