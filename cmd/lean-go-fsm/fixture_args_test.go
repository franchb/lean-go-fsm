package main

import "testing"

func TestFlatFixtureModes(t *testing.T) {
	for _, tc := range []struct {
		flags []string
		want  flatFixtureMode
	}{
		{nil, handledFixtures},
		{[]string{"--complete"}, completeFixtures},
		{[]string{"--two-commands"}, twoCommandFixtures},
		{[]string{"--lifecycle"}, lifecycleFixtures},
		{[]string{"--lifecycle", "--two-commands"}, lifecyclePairs},
		{[]string{"--outcomes"}, outcomeFixtures},
		{[]string{"--outcomes", "--two-commands"}, outcomePairs},
	} {
		args := append([]string{"fixtures"}, tc.flags...)
		got, ok := flatFixtureArgs(append(args, "path with spaces/Order.lean"))
		if !ok || got != tc.want {
			t.Errorf("flags %v: got %+v, want %+v", tc.flags, got, tc.want)
		}
	}
	for _, args := range [][]string{
		{"fixtures", "--typed", "x"}, {"fixtures", "--typed", "--reasons", "x"},
		{"fixtures", "--lifecycle", "--outcomes", "x"}, {"fixtures", "--two-commands", "--lifecycle", "x"},
		{"fixtures", "--complete", "--outcomes", "x"}, {"export", "x"},
	} {
		if _, ok := flatFixtureArgs(args); ok {
			t.Errorf("accepted %v as flat", args)
		}
	}
}
