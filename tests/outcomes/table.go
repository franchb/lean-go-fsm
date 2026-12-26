package reservation

import "github.com/franchb/lean-go-fsm/gotable"

// Original is the upgrade baseline, before the audit event.
var Original = gotable.Table[string, string, string]{
	Properties: []gotable.Property{gotable.Absorbing("declined")},
	Progress:   []gotable.ProgressRule{gotable.Within(1, "held", "declined")}, FixtureLimit: 16,
	Name: "Reservation", States: []string{"new", "held", "declined"}, Initial: "new",
	Events:  []string{"reserveAvailable", "reserveUnavailable", "retry", "confirm"},
	Actions: []string{"hold", "log"},
	Rows: []gotable.Row[string, string, string]{
		{Source: "new", Event: "reserveAvailable", Target: "held", Actions: []string{"hold", "log"}},
		{Source: "new", Event: "reserveUnavailable", Target: "declined"},
		{Source: "declined", Event: "retry", Target: "declined"},
		{Source: "held", Event: "confirm", Target: "held"},
	},
	Outcomes: []gotable.Outcome[string, string]{
		{Source: "new", Event: "reserveAvailable", Result: "Reserved"},
		{Source: "new", Event: "reserveUnavailable", Result: "SoldOut"},
		{Source: "declined", Event: "retry", Result: "SoldOut"},
		{Source: "held", Event: "confirm", Result: "Déjà confirmé"},
	},
}

// Table adds an explicitly silent operation without changing old replies.
func Table() gotable.Table[string, string, string] {
	t := Original
	t.Events = append(t.Events, "audit")
	t.Rows = append(t.Rows, gotable.Row[string, string, string]{Source: "held", Event: "audit", Target: "held"})
	t.Outcomes = append(t.Outcomes, gotable.Outcome[string, string]{Source: "held", Event: "audit", Result: "NoReply"})
	return t
}

// Extended adds one reconstructible flag and another that needs the
// history of retries when the old state is declined.
func Extended() gotable.Table[string, string, string] {
	t := Table()
	t.InferenceLimit = 32
	t.Properties = append(t.Properties[:len(t.Properties):len(t.Properties)], gotable.AtMostOnce("hold"), gotable.NeverAfter("hold", "retry"))
	return t
}
