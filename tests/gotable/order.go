package kiosk

import "github.com/franchb/lean-go-fsm/gotable"

const (
	Created        State  = "created"
	Awaiting       State  = "awaiting"
	Paid           State  = "paid"
	Shipped        State  = "shipped"
	Cancelled      State  = "cancelled"
	Submit         Event  = "submit"
	ConfirmPayment Event  = "confirmPayment"
	Ship           Event  = "ship"
	Cancel         Event  = "cancel"
	Dispatch       Action = "dispatch"
	Charge         Action = "charge"
	Release        Action = "release"
	Refund         Action = "refund"
)

var Order = gotable.Table[State, Event, Action]{
	Name: "Checkout", StrictCoverage: true, Initial: Created,
	States:  []State{Created, Awaiting, Paid, Shipped, Cancelled},
	Events:  []Event{Submit, ConfirmPayment, Ship, Cancel},
	Actions: []Action{Dispatch, Charge, Release, Refund},
	Rows: []gotable.Row[State, Event, Action]{
		{Source: Created, Event: Submit, Target: Awaiting},
		{Source: Awaiting, Event: ConfirmPayment, Target: Paid, Actions: []Action{Charge}},
		{Source: Paid, Event: Ship, Target: Shipped, Actions: []Action{Dispatch}},
		{Source: Awaiting, Event: Cancel, Target: Cancelled},
		{Source: Paid, Event: Cancel, Target: Cancelled, Actions: []Action{Release, Refund}},
	},
	Progress: []gotable.ProgressRule{gotable.Within(3, Shipped, Cancelled), gotable.Eventually(Shipped, Cancelled), gotable.After(Submit, gotable.Within(2, Shipped, Cancelled))},
	Properties: []gotable.Property{
		gotable.RequiresBefore(Dispatch, ConfirmPayment),
		gotable.NeverAfter(Dispatch, Cancel),
		gotable.ActionBefore(Charge, Refund),
		gotable.ActionBefore(Release, Refund),
		gotable.AtMostOnce(Charge),
	},
}
