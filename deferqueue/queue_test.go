package deferqueue

import (
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestReplayReentersHoldingState(t *testing.T) {
	var scratch [1]string
	p := Policy[bool, string, string]{
		Capacity: 2, Holding: func(s bool) bool { return s },
		Deferrable: func(e string) bool { return e != "ready" },
		Step: func(_ bool, e string) (bool, []string) {
			scratch[0] = e
			return e == "reconnect", scratch[:]
		},
	}
	s := Snapshot[bool, string]{true, 2, []Command[string]{{1, "reconnect"}, {2, "configure"}}}
	next, got, err := p.Dispatch(s, "ready")
	if err != nil || !next.State || !reflect.DeepEqual(next.Pending, s.Pending[1:]) ||
		len(got) != 2 || got[0].Actions[0] != "ready" || got[1].ID != 1 || got[1].Actions[0] != "reconnect" {
		t.Fatalf("first exit = %+v, %+v, %v", next, got, err)
	}
	final, got, err := p.Dispatch(next, "ready")
	if err != nil || final.State || len(final.Pending) != 0 || len(got) != 2 || got[1].ID != 2 || got[1].Actions[0] != "configure" {
		t.Fatalf("next exit = %+v, %+v, %v", final, got, err)
	}
	next.Pending[0].Event = "edited"
	if s.Pending[1].Event != "configure" {
		t.Fatal("replay changed the old snapshot's queue")
	}
}

func TestInvalidSnapshotRejectsBeforeStep(t *testing.T) {
	p := Policy[bool, int, int]{
		Capacity: 2, Holding: func(s bool) bool { return s }, Deferrable: func(e int) bool { return e > 0 },
		Step: func(bool, int) (bool, []int) { t.Fatal("stepped an invalid snapshot"); return false, nil },
	}
	for _, s := range []Snapshot[bool, int]{
		{true, 3, []Command[int]{{1, 1}, {2, 1}, {3, 1}}},
		{false, 1, []Command[int]{{1, 1}}},
		{true, 3, []Command[int]{{0, 1}}},
		{true, 3, []Command[int]{{2, 1}, {2, 1}}},
		{true, 3, []Command[int]{{4, 1}}},
		{true, 3, []Command[int]{{1, 0}}},
	} {
		next, got, err := p.Dispatch(s, 0)
		if err == nil || !reflect.DeepEqual(next, s) || len(got) != 0 {
			t.Fatalf("accepted invalid snapshot %+v", s)
		}
	}
	s := Snapshot[bool, int]{LastID: math.MaxUint64}
	if _, _, err := p.Dispatch(s, 1); !errors.Is(err, ErrIDExhausted) {
		t.Fatalf("ID exhaustion = %v", err)
	}
}
