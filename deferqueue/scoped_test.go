package deferqueue

import (
	"reflect"
	"slices"
	"testing"
)

func TestScopedReplaySwitchesActivation(t *testing.T) {
	type state struct {
		epoch   int
		holding bool
	}
	policy := ScopedPolicy[state, string, int, int]{
		Activation: func(s state) (int, bool) { return s.epoch, s.epoch != 0 },
		Policy: Policy[state, string, int]{
			Capacity: 2, Holding: func(s state) bool { return s.holding },
			Deferrable: func(e string) bool { return e != "release" },
			Step: func(s state, e string) (state, []int) {
				switch e {
				case "release":
					s.holding = false
				case "replace":
					s.epoch++
				default:
					t.Fatalf("command reached another activation: %s", e)
				}
				return s, []int{s.epoch}
			},
		},
	}
	s := ScopedSnapshot[state, string, int]{
		Snapshot:   Snapshot[state, string]{State: state{1, true}, LastID: 2, Pending: []Command[string]{{1, "replace"}, {2, "config"}}},
		QueueOwner: new(1),
	}
	next, result, err := policy.Dispatch(s, "release")
	if err != nil || next.State != (state{2, false}) || next.QueueOwner != nil || len(next.Pending) != 0 ||
		len(result.Delivered) != 2 || result.Delivered[1].ID != 1 || !slices.Equal(result.Discarded, s.Pending[1:]) {
		t.Fatalf("after replacement: %+v %+v, %v", next, result, err)
	}
	for _, owner := range []*int{nil, new(2)} {
		s.QueueOwner = owner
		got, batch, err := policy.Dispatch(s, "release")
		if err == nil || !reflect.DeepEqual(s, got) || len(batch.Delivered)+len(batch.Discarded) != 0 {
			t.Fatalf("accepted inconsistent queue owner: %+v %+v, %v", got, batch, err)
		}
	}
}
