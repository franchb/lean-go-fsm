package executor_test

import (
	"testing"

	m "example.org/executor/machine"
)

func TestOccurrenceKeys(t *testing.T) {
	p := m.EffectPlan{Workflow: "account", Operation: "bulk", Actions: []string{
		"GoCancellation.Action.NotifyProvider", "GoCancellation.Action.NotifyProvider",
	}}
	first := m.DeliveryKey{Workflow: "account", Operation: "bulk"}
	second := first
	second.Ordinal = 1
	for _, key := range []m.DeliveryKey{second, {Workflow: "other", Operation: "bulk"}, {Workflow: "account", Operation: "retry"}} {
		if next, err := p.Acknowledge(key); err == nil || next.Next != 0 {
			t.Fatal(key, next, err)
		}
	}
	next, err := p.Acknowledge(first)
	if err != nil || next.Next != 1 || p.Next != 0 {
		t.Fatal(next, err)
	}
	if _, err := next.Acknowledge(first); err == nil {
		t.Fatal("stale acknowledgment")
	}
	done, err := next.Acknowledge(second)
	if err != nil || done.Next != 2 {
		t.Fatal(done, err)
	}
	if _, err := done.Acknowledge(second); err == nil {
		t.Fatal("advanced a completed plan")
	}
	bad := p
	bad.Next = -1
	wrong := p
	wrong.Actions = []string{p.Actions[0], "GoCancellation.Action.RemoveShares"}
	for _, v := range []m.EffectPlan{{}, bad, wrong, done} {
		if _, err := v.DeliverNext(t.Context(), func(m.DeliveryKey) m.ExternalHandlers { t.Fatal("invalid plan released"); return nil }); err == nil {
			t.Fatal(v)
		}
	}
}

func TestRefusedStage(t *testing.T) {
	d, p, err := m.Stage(t.Context(), "account", "retry", m.Initial(), m.EventRetry(), nil)
	if err != nil || d.Handled || p.Validate() == nil {
		t.Fatal(d, p, err)
	}
	if _, _, err := m.Stage(t.Context(), "", "cancel", m.Initial(), m.EventCancel(), nil); err == nil {
		t.Fatal("missing identity")
	}
	if _, _, err := m.Stage(t.Context(), "account", "\xff", m.Initial(), m.EventRetry(), nil); err == nil {
		t.Fatal("invalid UTF-8 in JSON identity")
	}
}
