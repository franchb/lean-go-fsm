package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/gotable"
)

func TestOutcomeContract(t *testing.T) {
	type table = gotable.Table[string, string, string]
	legacy := table{Name: "Door", Initial: "open", States: []string{"open"}, Events: []string{"knock"}, Rows: []gotable.Row[string, string, string]{{Source: "open", Event: "knock", Target: "open"}}}
	enabled := legacy
	enabled.Outcomes = []gotable.Outcome[string, string]{{Source: "open", Event: "knock", Result: "NoReply"}}
	for _, tc := range []struct {
		name              string
		current           table
		prior             *table
		outcomes, upgrade bool
	}{
		{"legacy", legacy, nil, false, false},
		{"new", enabled, nil, true, false},
		{"adopt", enabled, &legacy, true, false},
		{"protect", enabled, &enabled, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := checkedTable{Table: tc.current, Previous: tc.prior}
			var b bytes.Buffer
			if err := goTableTemplates.ExecuteTemplate(&b, "contract.json.tmpl", model); err != nil {
				t.Fatal(err)
			}
			var c struct {
				Roots  []string
				Claims []struct{ Theorem string }
			}
			if err := json.Unmarshal(b.Bytes(), &c); err != nil {
				t.Fatal(err)
			}
			has := func(name string) bool {
				return slices.ContainsFunc(c.Claims, func(v struct{ Theorem string }) bool { return v.Theorem == "GoDoorProofs."+name })
			}
			if !has("allPairs") || !has("allTraces") || has("oldOutcomes") != tc.upgrade ||
				has("outcomePairs") != tc.outcomes || has("outcomeStreams") != tc.outcomes ||
				slices.Contains(c.Roots, "GoDoor.outcomeFor") != tc.outcomes || slices.Contains(c.Roots, "GoDoor.outcomeBytes") != tc.outcomes {
				t.Fatal(b.String())
			}
		})
	}
}
