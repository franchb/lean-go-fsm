package reservation

import "github.com/franchb/lean-go-fsm/gotable"

// A handled retry can report SoldOut without granting a shipment or
// extending the deadline for a reservation that is already in progress.
var Fulfillment = gotable.Table[string, string, string]{
	Name: "Fulfillment", Initial: "empty", States: []string{"empty", "stocked", "packing", "checked", "done"},
	Events: []string{"retry", "stock", "send", "cancel"}, Actions: []string{"ship"}, FixtureLimit: 32,
	Rows: []gotable.Transition{
		{Source: "empty", Event: "retry", Target: "empty"},
		{Source: "empty", Event: "stock", Target: "stocked"},
		{Source: "stocked", Event: "retry", Target: "packing"},
		{Source: "packing", Event: "retry", Target: "checked"},
		{Source: "checked", Event: "send", Target: "done", Actions: []string{"ship"}},
		{Source: "packing", Event: "cancel", Target: "done"},
	},
	Outcomes: []gotable.Outcome[string, string]{
		{Source: "empty", Event: "retry", Result: "SoldOut"}, {Source: "empty", Event: "stock", Result: "Available"}, {Source: "stocked", Event: "retry", Result: "Reserved"},
		{Source: "packing", Event: "retry", Result: "SoldOut"}, {Source: "checked", Event: "send", Result: "Shipped"}, {Source: "packing", Event: "cancel", Result: "Cancelled"},
	},
	Properties: []gotable.Property{gotable.ConsumesResult("ship", "retry", "Reserved", "cancel"), gotable.RequiresResult("ship", "retry", "Reserved")},
	Progress:   []gotable.ProgressRule{gotable.AfterResult("retry", "Reserved", gotable.Within(2, "done"))},
}
