package checkpoint

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"unicode/utf8"
)

// Command describes the expected destination and complete canonical input of
// a source occurrence. Stream must uniquely identify one ordered partition.
type Command struct {
	Stream, Workflow, Event string
	Input                   []byte
}

// CommandRecord comes from an authoritative read of the command store.
// Committed means the decision and its effect plan are durable, independently
// of whether the provider has finished delivery.
type CommandRecord struct {
	Workflow, Operation, Event string
	Input                      []byte
	Committed                  bool
}

var (
	ErrStaleTicket     = errors.New("checkpoint: no matching pending ticket")
	ErrCommandPending  = errors.New("checkpoint: command not committed")
	ErrCommandMismatch = errors.New("checkpoint: command receipt does not match source record")
)

// Operation derives a stable executor operation ID. Retrying an occurrence
// changes the attempt but never the operation. Reserve the source1/ namespace
// in each destination workflow for these IDs.
func (t Ticket) Operation(stream string) (string, error) {
	if stream == "" || !utf8.ValidString(stream) {
		return "", fmt.Errorf("checkpoint: invalid stream")
	}
	return fmt.Sprintf("source1/%s/%d/%d/%d", base64.RawURLEncoding.EncodeToString([]byte(stream)), t.Generation, t.Position, t.ID), nil
}

// ConfirmCommand reconciles the current submission against durable evidence.
// Supply an authoritative lookup, never a proposed receipt from an open
// transaction. A missing or unresolved record leaves the ticket pending.
// As with Save, serialize the callback with the reader. It must not reenter.
func (r *Reader) ConfirmCommand(t Ticket, expected Command, lookup func(workflow, operation string) (CommandRecord, error)) error {
	if r.unresolved != 0 {
		return ErrUnknown
	}
	s := find(r.slots, t.Position)
	if s == nil || t.Attempt == 0 || s.status != 0 || r.ticket(s) != t {
		return ErrStaleTicket
	}
	id, err := t.Operation(expected.Stream)
	if err != nil {
		return err
	}
	if lookup == nil || expected.Workflow == "" || expected.Event == "" {
		return fmt.Errorf("checkpoint: missing lookup, workflow or event")
	}
	record, err := lookup(expected.Workflow, id)
	if err != nil {
		return err
	}
	if !record.Committed {
		return ErrCommandPending
	}
	if record.Workflow != expected.Workflow || record.Operation != id || record.Event != expected.Event || !bytes.Equal(record.Input, expected.Input) {
		return ErrCommandMismatch
	}
	if !r.Receive(t, Confirmed) {
		return ErrStaleTicket
	}
	return nil
}
