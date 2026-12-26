package executor_test

import (
	"context"
	"testing"

	m "example.org/executor/silent"
)

// The empty action alphabet must work with the ordinary outcome and snapshot API.
func TestSilentDecision(t *testing.T) {
	run := func(ctx context.Context, evaluate func(m.State, m.LocalHandlers) (m.Decision, error)) (m.CommitStatus, error) {
		d, err := evaluate(m.Initial(), nil)
		if err != nil || !d.Handled {
			return m.RolledBack, err
		}
		return m.Committed, nil
	}
	ack, err := m.Execute(t.Context(), m.EventAck(), run, nil)
	if err != nil || !ack.Handled || ack.Result != "AlreadyDone" || ack.Commit != m.Committed {
		t.Fatal(ack, err)
	}
	denied, err := m.Execute(t.Context(), m.EventCancel(), run, nil)
	if err != nil || denied.Handled || denied.Result != "" || denied.Commit != m.RolledBack {
		t.Fatal(denied, err)
	}
	if _, err := ack.State.MarshalJSON(); err != nil {
		t.Fatal(err)
	}
}

func TestReplayBusinessReceipt(t *testing.T) {
	q := m.CommandRequest{Workflow: "cart", Operation: "ack", Event: m.EventAck(), Input: []byte{1, 2}}
	fresh := m.CommandEvidence{CanStage: true}
	stage := func(evidence m.CommandEvidence, revision uint64) (m.CommandProposal, error) {
		return m.StageCommand(t.Context(), q, evidence, m.Initial(), revision, nil)
	}
	p, err := stage(fresh, 1)
	if err != nil || p.Receipt == nil || p.Receipt.Result != "AlreadyDone" || p.Plan == nil || len(p.Plan.Actions) != 0 {
		t.Fatal(p, err)
	}
	recorded := m.CommandEvidence{Recorded: p.Receipt}
	replay, err := stage(recorded, 2)
	if err != nil || replay.Plan != nil || replay.Receipt == nil || replay.Receipt.Result != "AlreadyDone" || replay.Receipt.Revision != 1 {
		t.Fatal(replay, err)
	}
	q.Input[0] = 3
	replay.Receipt.Input[1] = 4
	if p.Receipt.Input[0] != 1 || p.Receipt.Input[1] != 2 {
		t.Fatal("aliased persisted input")
	}
	recorded.CanStage = true
	if _, err := stage(recorded, 2); err == nil {
		t.Fatal("contradictory evidence")
	}
	if _, err := stage(fresh, 0); err == nil {
		t.Fatal("accepted revision zero")
	}
	q.Event = m.EventCancel()
	declined, err := stage(fresh, 2)
	if err != nil || declined.Receipt != nil || declined.Plan != nil {
		t.Fatal(declined, err)
	}
}
