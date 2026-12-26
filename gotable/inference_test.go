package gotable

import (
	"errors"
	"slices"
	"testing"
)

func TestInferByOldFlag(t *testing.T) {
	old := Table[string, string, string]{Name: "One", Initial: "one", States: []string{"one"}, Events: []string{"grant", "miss"}, Actions: []string{"send", "other"}, Rows: []Transition{{"one", "grant", "one", nil}}, Properties: []Property{RequiresBefore("send", "grant")}}
	next := old
	next.Properties = []Property{RequiresBefore("other", "grant")}
	next.InferenceLimit = 2
	next.Events = append(slices.Clone(next.Events), "future")
	next.Rows = append(slices.Clone(next.Rows), Transition{"one", "future", "one", nil})
	effective, err := Upgrade(old, next)
	if err != nil {
		t.Fatal(err)
	}
	inf, err := InferMemory(old, effective)
	if err != nil || len(inf.Unique) != 2 || len(inf.Conflicts) != 0 {
		t.Fatal(err, inf)
	}
	for _, seen := range []bool{true, false} {
		flags, err := inf.resolve("one", []bool{seen})
		if err != nil || !slices.Equal(flags, []bool{seen, seen}) {
			t.Fatal(flags, err)
		}
	}
	if _, err = inf.resolve("unreachable", nil); !errors.Is(err, ErrCheckpoint) {
		t.Fatal(err)
	}
	effective.InferenceLimit = 1
	if i, err := InferMemory(old, effective); i != nil || !errors.Is(err, ErrReplayRequired) {
		t.Fatal("incomplete certificate", err)
	}
	effective.InferenceLimit = -1
	if _, err = effective.Compile(); err == nil {
		t.Fatal("negative bound")
	}
}
