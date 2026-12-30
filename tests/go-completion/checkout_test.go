package checkout_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	m "example.org/go-completion/machine"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestCheckoutSettlesBeforeReturning(t *testing.T) {
	s, actions := m.Start()
	startup := []m.Action{m.ActionOpenCheckout(), m.ActionBeginValidation(), m.ActionCheckAddress()}
	if s != m.Initial() || s != m.StateCheckingAddress() || !slices.Equal(actions, startup) {
		t.Fatalf("startup = %v %v", s, actions)
	}
	payment := m.EventPaymentVerified()
	if m.Enabled(s, payment) {
		t.Fatal("payment enabled before address verification")
	}
	s, actions = m.Step(s, m.EventAddressVerified())
	if s != m.StateCheckingPayment() || !slices.Equal(actions, []m.Action{m.ActionCheckPayment()}) {
		t.Fatalf("address verification = %v %v", s, actions)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var saved m.State
	if err := json.Unmarshal(raw, &saved); err != nil || !m.Enabled(saved, payment) {
		t.Fatal(saved, err)
	}
	s, actions = m.Step(saved, payment)
	want := []m.Action{m.ActionRecordPayment(), m.ActionMarkValidated(), m.ActionCloseValidation(), m.ActionApproveOrder(), m.ActionNotifyReady()}
	if s != m.StateReadyToCharge() || !slices.Equal(actions, want) || m.InState(s, m.NodeValidating()) {
		t.Fatalf("payment = %v %v, want ReadyToCharge %v", s, actions, want)
	}
	if next, again := m.Step(s, payment); m.Enabled(s, payment) || next != s || len(again) != 0 {
		t.Fatalf("duplicate payment = %v %v", next, again)
	}
}

type local []m.Action

func (l *local) record(a m.Action) error {
	*l = append(*l, a)
	return nil
}

func (l *local) OpenCheckout(context.Context) error    { return l.record(m.ActionOpenCheckout()) }
func (l *local) BeginValidation(context.Context) error { return l.record(m.ActionBeginValidation()) }
func (l *local) RecordPayment(context.Context) error   { return l.record(m.ActionRecordPayment()) }
func (l *local) MarkValidated(context.Context) error   { return l.record(m.ActionMarkValidated()) }
func (l *local) CloseValidation(context.Context) error { return l.record(m.ActionCloseValidation()) }

func TestOneStagedPlanPerSettledResult(t *testing.T) {
	var tx local
	start, first, err := m.StageStart(t.Context(), "order", "start", nil, &tx)
	if err != nil || !start.Handled || start.State != m.StateCheckingAddress() ||
		!slices.Equal(tx, []m.Action{m.ActionOpenCheckout(), m.ActionBeginValidation()}) ||
		!slices.Equal(first.Actions, []string{m.ActionCheckAddress().String()}) {
		t.Fatal(start, tx, first, err)
	}
	tx = nil
	s, _ := m.Step(start.State, m.EventAddressVerified())
	result, plan, err := m.Stage(t.Context(), "order", "pay", s, m.EventPaymentVerified(), &tx)
	if err != nil || !result.Handled || result.State != m.StateReadyToCharge() ||
		!slices.Equal(tx, []m.Action{m.ActionRecordPayment(), m.ActionMarkValidated(), m.ActionCloseValidation()}) ||
		!slices.Equal(plan.Actions, []string{m.ActionApproveOrder().String(), m.ActionNotifyReady().String()}) {
		t.Fatal(result, tx, plan, err)
	}
}

func TestAutomaticCycleDiagnostic(t *testing.T) {
	chart := gotable.Chart[string, string, string]{
		Name: "Loop", Initial: "review", Events: []string{"pay"},
		Nodes: []gotable.Node[string, string]{{ID: "review"}, {ID: "approve"}},
		Always: []gotable.Automatic[string, string]{
			{Source: "review", Target: "approve"},
			{Source: "approve", Target: "review"},
		},
	}
	if _, err := chart.Flatten(); err == nil || !strings.Contains(err.Error(), "automatic cycle: review -> approve -> review") {
		t.Fatalf("missing cycle witness: %v", err)
	}
}
