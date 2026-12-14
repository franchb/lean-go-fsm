package link_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"example.org/link"
)

func TestGuardFixtures(t *testing.T) {
	type row struct {
		Source, Target, Trigger string
		Value                   uint8
		Enabled                 bool
	}
	var f struct {
		Schema, Machine, Initial string
		Values                   []int
		Cases                    [][]row
	}
	data, err := os.ReadFile("boundaries.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	want := []int{0, 31, 32, 33, 199, 200, 201, 255}
	if f.Schema != "lean-go-fsm/guard-fixtures/v1" || f.Machine != "StatelessTriage" || f.Initial != "triage" || !slices.Equal(f.Values, want) {
		t.Fatal(f.Schema, f.Machine, f.Initial, f.Values)
	}
	type probe struct {
		state, trigger string
		value          uint8
	}
	seen := map[probe]bool{}
	for _, trace := range f.Cases {
		sm := link.Triage()
		if len(trace) == 0 || len(trace) > 2 {
			t.Fatal("unexpected setup length", trace)
		}
		for _, r := range trace {
			if sm.MustState() != r.Source {
				t.Fatal("source", r)
			}
			enabled, err := sm.CanFire(r.Trigger, r.Value)
			if err != nil || enabled != r.Enabled {
				t.Fatal(r, enabled, err)
			}
			if err := sm.Fire(r.Trigger, r.Value); (err == nil) != r.Enabled || sm.MustState() != r.Target {
				t.Fatal(r, err, sm.MustState())
			}
		}
		r := trace[len(trace)-1]
		seen[probe{r.Source, r.Trigger, r.Value}] = true
	}
	if len(seen) != 64 || len(f.Cases) != 64 {
		t.Fatal("missing or duplicate probes", len(seen), len(f.Cases))
	}
}
