package reservation_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	r "example.org/reservation"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestInferNewRules(t *testing.T) {
	var before, after bytes.Buffer
	if err := r.Original.Write(&before); err != nil {
		t.Fatal(err)
	}
	next, err := gotable.Upgrade(r.Original, r.Extended())
	if err != nil {
		t.Fatal(err)
	}
	if err = next.Write(&after); err != nil {
		t.Fatal(err)
	}
	old, err := r.Original.Compile()
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := func(doc string, events ...string) []byte {
		t.Helper()
		m, err := gotable.StartMonitor(doc, "new", nil)
		if err != nil {
			t.Fatal(err)
		}
		s := "new"
		for _, e := range events {
			d := old.Decide(s, e)
			if err = m.ObserveDecision(gotable.ObservedDecision{Observation: gotable.Observation{Event: e, Handled: d.Handled, State: d.State, Actions: d.Actions}, Result: d.Result}); err != nil {
				t.Fatal(err)
			}
			s = d.State
		}
		raw, err := m.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	receipt := checkpoint(before.String(), "reserveAvailable")
	live, err := gotable.MigrateMonitor(before.String(), after.String(), receipt)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := live.Checkpoint()
	if err != nil || !bytes.Equal(actual, checkpoint(after.String(), "reserveAvailable")) {
		t.Fatal("inferred permission differs from replay", err)
	}
	_, err = gotable.MigrateMonitor(before.String(), after.String(), checkpoint(before.String(), "reserveUnavailable"))
	var c *gotable.InferenceConflict
	if !errors.As(err, &c) || !errors.Is(err, gotable.ErrReplayRequired) || slices.Equal(c.LeftFlags, c.RightFlags) {
		t.Fatal(err)
	}
	if !bytes.Equal(checkpoint(before.String(), c.Left...), checkpoint(before.String(), c.Right...)) || bytes.Equal(checkpoint(after.String(), c.Left...), checkpoint(after.String(), c.Right...)) {
		t.Fatal("invalid ambiguity witness", c)
	}
	next.InferenceLimit = 1
	after.Reset()
	if err = next.Write(&after); err != nil {
		t.Fatal(err)
	}
	if _, err = gotable.MigrateMonitor(before.String(), after.String(), receipt); !errors.Is(err, gotable.ErrReplayRequired) {
		t.Fatal("partial search", err)
	}
}
