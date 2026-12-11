package link_test

import (
	"slices"
	"testing"

	model "example.org/link/labels"
)

func TestPermittedTriggerLabels(t *testing.T) {
	for value, want := range [][]string{{""}, {"", "tick/7", "着"}, {}} {
		got := model.PermittedTriggers(model.Initial(), uint8(value))
		if !slices.Equal(got, want) {
			t.Fatalf("byte %d: got %q, want %q", value, got, want)
		}
	}
}
