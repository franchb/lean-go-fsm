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
