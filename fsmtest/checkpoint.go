package fsmtest

import (
	"fmt"
	"slices"

	"github.com/franchb/lean-go-fsm/checkpoint"
)

// CheckpointObservation keeps cumulative sink attempts and successful
// receipts separate from the reader's decision and the cursor store. Read
// Saves at entry to the store, and Stored independently from durable state.
type CheckpointObservation struct {
	Attempts, Confirmations []checkpoint.Ticket
	Proposal                uint64
	Advance                 bool
	Saves                   []uint64
	Saved                   uint64
	Known                   bool
	Stored                  uint64
}

// CheckCheckpoint reports the first divergent observation at a named step.
// Compare after each operation, including timeouts and lost replies.
func CheckCheckpoint(step string, want, got CheckpointObservation) error {
	switch {
	case step == "":
		return fmt.Errorf("fsmtest: missing checkpoint step")
	case !slices.Equal(got.Attempts, want.Attempts):
		return fmt.Errorf("checkpoint %q: attempts %v, want %v", step, got.Attempts, want.Attempts)
	case !slices.Equal(got.Confirmations, want.Confirmations):
		return fmt.Errorf("checkpoint %q: confirmations %v, want %v", step, got.Confirmations, want.Confirmations)
	case got.Proposal != want.Proposal || got.Advance != want.Advance:
		return fmt.Errorf("checkpoint %q: proposal (%d, %t), want (%d, %t)", step, got.Proposal, got.Advance, want.Proposal, want.Advance)
	case !slices.Equal(got.Saves, want.Saves):
		return fmt.Errorf("checkpoint %q: saves %v, want %v", step, got.Saves, want.Saves)
	case got.Saved != want.Saved || got.Known != want.Known:
		return fmt.Errorf("checkpoint %q: saved (%d, %t), want (%d, %t)", step, got.Saved, got.Known, want.Saved, want.Known)
	case got.Stored != want.Stored:
		return fmt.Errorf("checkpoint %q: stored %d, want %d", step, got.Stored, want.Stored)
	}
	return nil
}
