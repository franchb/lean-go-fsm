package consumer_test

import (
	"encoding/json"
	"slices"
	"testing"

	checkout "github.com/franchb/lean-go-fsm/examples/checkout/machine"
	"github.com/franchb/lean-go-fsm/runner"
)

func TestCheckoutSettlesBeforeReturning(t *testing.T) {
	s, actions := checkout.Start()
	startup := []checkout.Action{checkout.ActionOpenCheckout(), checkout.ActionBeginValidation(), checkout.ActionCheckAddress()}
	if s != checkout.Initial() || s != checkout.StateCheckingAddress() || !slices.Equal(actions, startup) {
		t.Fatalf("Start = %v %v", s, actions)
	}
	payment := checkout.EventPaymentVerified()
	if checkout.Enabled(s, payment) {
		t.Fatal("payment verification enabled before address verification")
	}
	s, actions = checkout.Step(s, checkout.EventAddressVerified())
	if s != checkout.StateCheckingPayment() || !slices.Equal(actions, []checkout.Action{checkout.ActionCheckPayment()}) {
		t.Fatalf("address verification = %v %v", s, actions)
	}

	// Resume a persisted stable checkout before submitting the last external command.
	saved, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var restored checkout.State
	if err := json.Unmarshal(saved, &restored); err != nil {
		t.Fatal(err)
	}
	if !checkout.Enabled(restored, payment) {
		t.Fatal("payment verification disabled after restore")
	}
	s, actions = checkout.Step(restored, payment)
	want := []checkout.Action{
		checkout.ActionRecordPayment(), checkout.ActionMarkValidated(), checkout.ActionCloseValidation(),
		checkout.ActionApproveOrder(), checkout.ActionNotifyReady(),
	}
	if s != checkout.StateReadyToCharge() || !slices.Equal(actions, want) {
		t.Fatalf("final validation = %v %v, want ReadyToCharge %v", s, actions, want)
	}
	next, again := checkout.Step(s, payment)
	if checkout.Enabled(s, payment) || next != s || len(again) != 0 {
		t.Fatalf("repeated validation = %v %v", next, again)
	}
}

func TestCheckoutDrainsRaisedEventsBeforeQueuedCancel(t *testing.T) {
	s, _ := checkout.Step(checkout.Initial(), checkout.EventAddressVerified())
	audit := checkout.EventVerifyAndAudit()
	entered, proceed := make(chan struct{}), make(chan struct{})
	var calls []checkout.Event
	step := func(s checkout.State, e checkout.Event) (checkout.State, []checkout.Action) {
		calls = append(calls, e)
		if e == audit {
			close(entered)
			<-proceed
		}
		return checkout.Step(s, e)
	}
	mailbox := runner.NewMailbox(s, step, nil)
	first := mailbox.Submit(audit)
	<-entered
	cancel := checkout.EventCancel()
	second := mailbox.Submit(cancel)
	close(proceed)

	s, actions, err := first.Wait()
	want := []checkout.Action{
		checkout.ActionRecordPayment(), checkout.ActionMarkValidated(), checkout.ActionCloseValidation(),
		checkout.ActionApproveOrder(), checkout.ActionNotifyReady(),
		checkout.ActionAuditA(), checkout.ActionAuditB(), checkout.ActionAuditC(),
	}
	if err != nil || s != checkout.StateReadyToCharge() || !slices.Equal(actions, want) {
		t.Fatalf("audit receipt = %v %v %v, want ReadyToCharge %v", s, actions, err, want)
	}
	s, actions, err = second.Wait()
	if err != nil || s != checkout.StateCanceled() || !slices.Equal(actions, []checkout.Action{checkout.ActionCancelOrder()}) {
		t.Fatalf("cancel receipt = %v %v %v", s, actions, err)
	}
	if !slices.Equal(calls, []checkout.Event{audit, cancel}) {
		t.Fatalf("external Step calls = %v", calls)
	}
}
