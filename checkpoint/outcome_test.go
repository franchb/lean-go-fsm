package checkpoint

import (
	"errors"
	"testing"
)

func TestOutcomeEvidence(t *testing.T) {
	r := New(1, 5, 0)
	load(t, r, Occurrence{10, 1})
	ticket := issue(t, r, 10, true)
	q := Command{Stream: "s", Workflow: "w", Event: "ack"}
	id, _ := ticket.Operation(q.Stream)
	decision := CommandRecord{Workflow: q.Workflow, Event: q.Event, Operation: id, Committed: true}
	final := FinalRejection{CommandRecord: decision, State: "pending", Reason: "not-started"}
	for _, record := range []OutcomeRecord{{}, {Decision: &decision, Rejection: &final}, {Rejection: &FinalRejection{CommandRecord: decision, State: "pending"}}} {
		err := r.ConfirmOutcome(ticket, q, func(string, string) (OutcomeRecord, error) { return record, nil })
		if !errors.Is(err, ErrCommandMismatch) {
			t.Fatal(record, err)
		}
		expect(t, r, 5, 5, 5)
	}
	lookup := func(string, string) (OutcomeRecord, error) { return OutcomeRecord{Rejection: &final}, nil }
	final.Committed = false
	if err := r.ConfirmOutcome(ticket, q, lookup); !errors.Is(err, ErrCommandPending) {
		t.Fatal(err)
	}
	final.Committed = true
	if err := r.ConfirmOutcome(ticket, q, lookup); err != nil {
		t.Fatal(err)
	}
	expect(t, r, 5, 10, 10)
}
