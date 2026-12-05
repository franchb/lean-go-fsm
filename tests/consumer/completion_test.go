package consumer_test

import (
	"encoding/json"
	"slices"
	"testing"

	checkout "github.com/franchb/lean-go-fsm/examples/checkout/machine"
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
