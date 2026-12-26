package gotable

import (
	"errors"
	"testing"
)

func TestUpgradeWithPlansRejectsInvalidBaseline(t *testing.T) {
	old := Table[string, string, string]{Name: "Mailer", States: []string{"s"}, Initial: "s", Events: []string{"send"},
		Actions: []string{"notify"}, Rows: []Row[string, string, string]{{"s", "send", "s", []string{"notify"}}},
		Executor: &Executor[string]{Phases: []ActionPhase[string]{{"notify", AfterCommit}}},
	}
	valid := DecodedPlan{Plan: EffectPlan{"w", "id", []string{"GoMailer.Action.Notify"}, 1}, Arguments: [][]byte{nil}}
	batch := []DecodedPlan{valid}
	if _, err := UpgradeWithPlans(old, old, batch, batch); err != nil {
		t.Fatal(err)
	}
	if _, err := UpgradeWithPlans(old, old, batch, nil); !errors.Is(err, ErrIncompatible) {
		t.Fatal("lost plan", err)
	}
	for name, edit := range map[string]func(*DecodedPlan){
		"unknown":           func(d *DecodedPlan) { d.Plan.Actions = []string{"GoMailer.Action.Other"} },
		"negative":          func(d *DecodedPlan) { d.Plan.Next = -1 },
		"overflow":          func(d *DecodedPlan) { d.Plan.Next = 2 },
		"missing arguments": func(d *DecodedPlan) { d.Arguments = nil },
		"missing key":       func(d *DecodedPlan) { d.Plan.Operation = "" },
	} {
		bad := valid
		edit(&bad)
		records := []DecodedPlan{bad}
		if _, err := UpgradeWithPlans(old, old, records, records); !errors.Is(err, ErrIncompatible) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
