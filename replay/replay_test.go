package replay_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/replay"
)

type session struct {
	state string
	data  []int
}

type adapter = replay.Adapter[int, session, []int]

func machine() adapter {
	return adapter{
		Restore: func(snapshot []byte) (session, error) {
			n := int(snapshot[0])
			snapshot[0]++
			return session{"idle", []int{n}}, nil
		},
		EnabledInput: func(s session, input int) bool { return false },
		StepInput: func(s session, input int) (session, []string) {
			return session{"running", []int{s.data[0] + input}}, []string{"stop", "stop", "start"}
		},
		View: func(s session) (string, []int) { return s.state, s.data },
	}
}

func TestFirstDifference(t *testing.T) {
	for _, field := range []string{"availability", "state", "data", "actions", "duplicate"} {
		t.Run(field, func(t *testing.T) {
			old, next := machine(), machine()
			step := next.StepInput
			calls := 0
			next.EnabledInput = func(s session, input int) bool {
				return field == "availability" && s.data[0] == 3
			}
			next.StepInput = func(s session, input int) (session, []string) {
				calls++
				s, actions := step(s, input)
				if calls == 2 {
					switch field {
					case "state":
						s.state = "done"
					case "data":
						s.data[0]++
					case "actions":
						actions[0], actions[2] = actions[2], actions[0]
					case "duplicate":
						actions = actions[1:]
					}
				}
				return s, actions
			}
			snapshot := []byte{2}
			diff, err := replay.Compare(snapshot, []int{1, 4, 8}, old, next, slices.Equal)
			if err != nil || diff == nil {
				t.Fatalf("diff = %+v, error = %v", diff, err)
			}
			if diff.Index != 1 || diff.Input != 4 || calls != 2 || diff.Old.Enabled || diff.Old.State != "running" || !slices.Equal(diff.Old.Data, []int{7}) || snapshot[0] != 2 {
				t.Fatalf("diff = %+v, calls = %d, snapshot = %v", diff, calls, snapshot)
			}
		})
	}
}

func TestAgreement(t *testing.T) {
	old, next := machine(), machine()
	old.StepInput = func(s session, _ int) (session, []string) { return s, nil }
	next.StepInput = func(s session, _ int) (session, []string) { return s, []string{} }
	for _, inputs := range [][]int{nil, {7, 8}} {
		diff, err := replay.Compare([]byte{5}, inputs, old, next, slices.Equal)
		if diff != nil || err != nil {
			t.Fatalf("inputs %v: %+v, %v", inputs, diff, err)
		}
	}
}

func TestRestore(t *testing.T) {
	failure := errors.New("invalid snapshot")
	for _, side := range []string{"old", "new", "state", "data"} {
		t.Run(side, func(t *testing.T) {
			old, next := machine(), machine()
			fail := func([]byte) (session, error) { return session{}, failure }
			switch side {
			case "old":
				old.Restore = fail
			case "new":
				next.Restore = fail
			case "state":
				next.View = func(s session) (string, []int) { return "other", s.data }
			case "data":
				next.View = func(s session) (string, []int) { return s.state, nil }
			}
			diff, err := replay.Compare([]byte{1}, nil, old, next, slices.Equal)
			if diff != nil || err == nil {
				t.Fatalf("diff = %+v, error = %v", diff, err)
			}
			if (side == "old" || side == "new") && !errors.Is(err, failure) {
				t.Fatal(err)
			}
		})
	}
}
