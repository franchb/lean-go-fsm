package fsmtest

import (
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/checkpoint"
)

func TestCheckCheckpoint(t *testing.T) {
	ticket := checkpoint.Ticket{Generation: 1, Position: 7, ID: 42, Attempt: 1}
	want := CheckpointObservation{
		Attempts: []checkpoint.Ticket{ticket}, Confirmations: []checkpoint.Ticket{ticket},
		Proposal: 7, Saves: []uint64{7}, Saved: 7, Known: true, Stored: 7,
	}
	if err := CheckCheckpoint("save", want, want); err != nil {
		t.Fatal(err)
	}
	if CheckCheckpoint("", want, want) == nil {
		t.Fatal("accepted unnamed observation")
	}
	for _, tc := range []struct {
		field  string
		mutate func(*CheckpointObservation)
	}{
		{"attempts", func(g *CheckpointObservation) { g.Attempts = append(g.Attempts, ticket); g.Saved = 0 }},
		{"confirmations", func(g *CheckpointObservation) { g.Confirmations = nil }},
		{"proposal", func(g *CheckpointObservation) { g.Advance = true }},
		{"saves", func(g *CheckpointObservation) { g.Saves = nil }},
		{"saved", func(g *CheckpointObservation) { g.Known = false }},
		{"stored", func(g *CheckpointObservation) { g.Stored = 0 }},
	} {
		got := want
		tc.mutate(&got)
		if err := CheckCheckpoint("save", want, got); err == nil || !strings.HasPrefix(err.Error(), "checkpoint \"save\": "+tc.field+" ") {
			t.Fatalf("%s: got %v", tc.field, err)
		}
	}
}
