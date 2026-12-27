package gotable

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func executorChart() exampleChart {
	c := example(Deep)
	c.Executor = &Executor[string]{Phases: []ActionPhase[string]{
		{"start", Transactional}, {"first", AfterCommit}, {"second", AfterCommit}, {"exit", Transactional},
	}}
	return c
}

func TestChartExecutorRoundtrip(t *testing.T) {
	c := executorChart()
	flat, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	c.Executor.Phases[1].Phase = Transactional
	var b bytes.Buffer
	if err := flat.Write(&b); err != nil {
		t.Fatal(err)
	}
	got, err := Read(&b)
	if err != nil {
		t.Fatal(err)
	}
	if got.Executor == nil || !slices.Equal(got.Executor.Phases, executorChart().Executor.Phases) ||
		!slices.Equal(got.Startup, []string{"start", "first"}) {
		t.Fatal(got)
	}
	// Revalidate phase order even on imported documents.
	got.Executor.Phases[0].Phase = AfterCommit
	got.Executor.Phases[2].Phase = Transactional
	if err := got.Write(&b); err == nil || b.Len() != 0 {
		t.Fatal(err)
	}
}

func TestChartExecutorPhaseWitness(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*exampleChart)
		path string
		list string
	}{
		{"initial descent", func(c *exampleChart) {
			c.Executor.Phases[0].Phase = AfterCommit
			c.Executor.Phases[1].Phase = Transactional
		}, `startup entering "a"`, `["start" "first"]`},
		{"parent fallback", func(c *exampleChart) {
			c.Executor.Phases[3].Phase = AfterCommit
			c.Handlers[1].Actions = []string{"start"}
		}, `chart path ["leave"]`, `["exit" "start"]`},
		{"deep history only", func(c *exampleChart) {
			c.Executor.Phases[0].Phase = AfterCommit
			c.Executor.Phases[2].Phase = Transactional
		}, `chart path ["next" "leave" "back"]`, `["start" "second"]`},
		{"transition then entry", func(c *exampleChart) {
			c.Handlers[2].Actions = []string{"second"}
		}, `chart path ["leave" "back"]`, `["second" "start" "first"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := executorChart()
			tc.edit(&c)
			if _, err := c.Flatten(); err == nil || !strings.Contains(err.Error(), tc.path) ||
				!strings.Contains(err.Error(), tc.list) || !strings.Contains(err.Error(), "occurrence 2") {
				t.Fatalf("want %s, %s, occurrence 2, got %v", tc.path, tc.list, err)
			}
		})
	}
}

func TestChartExecutorRestrictions(t *testing.T) {
	c := executorChart()
	flat, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	flat.Hierarchy.Guards = &GuardLayout{}
	if _, err := flat.Compile(); err == nil || !strings.Contains(err.Error(), "unguarded") {
		t.Fatal(err)
	}
	sub := Subchart[string, string, string, string, string]{Child: c}
	if _, err := sub.Flatten(); err == nil || !strings.Contains(err.Error(), "executor") {
		t.Fatal(err)
	}
}
