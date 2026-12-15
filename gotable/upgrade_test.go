package gotable

import (
	"errors"
	"slices"
	"testing"
)

func TestUpgradeRejectsPublicDrift(t *testing.T) {
	type table = Table[string, string, string]
	type row = Row[string, string, string]
	original := table{Name: "Door", Initial: "a", States: []string{"a", "b", "c"}, Events: []string{"push", "stay"}, Actions: []string{"light", "beep"},
		Startup: []string{"light"}, Rows: []row{{"a", "push", "b", []string{"light", "beep"}}, {"b", "stay", "b", nil}}}
	for _, mutate := range []func(*table){
		func(t *table) { t.Name = "Other" },
		func(t *table) { t.Initial = "b" },
		func(t *table) { t.Startup = nil },
		func(t *table) { t.Rows = t.Rows[:1] },
		func(t *table) { t.Rows[0].Target = "c" },
		func(t *table) { t.Rows[0].Actions = []string{"beep", "light"} },
		func(t *table) { t.Rows = append(t.Rows, row{"c", "stay", "c", nil}) },
		func(t *table) { t.States = t.States[:2] },
	} {
		next := original
		next.Rows = slices.Clone(original.Rows)
		mutate(&next)
		if _, err := Upgrade(original, next); !errors.Is(err, ErrIncompatible) {
			t.Fatal("accepted drift", next, err)
		}
	}
}

func TestUpgradePreservesProgress(t *testing.T) {
	type row = Row[string, string, string]
	old := Table[string, string, string]{Name: "Task", Initial: "a", States: []string{"a", "b"}, Events: []string{"close"}, Rows: []row{{"a", "close", "b", nil}}, Progress: []ProgressRule{Eventually("b")}}
	next := old
	next.Progress = nil
	next.Events = []string{"close", "retry"}
	next.Rows = append(next.Rows, row{"a", "retry", "a", nil})
	var bad *ProgressError
	if _, err := Upgrade(old, next); !errors.As(err, &bad) || !errors.Is(err, ErrIncompatible) {
		t.Fatal(err)
	}
}
