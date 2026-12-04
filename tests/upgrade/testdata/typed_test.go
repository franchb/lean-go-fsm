package upgrade_test

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	old "example.org/typed-upgrade/baseline"
	om "example.org/typed-upgrade/baseline/machine"
	next "example.org/typed-upgrade/candidate"
	nm "example.org/typed-upgrade/candidate/machine"
	"github.com/franchb/lean-go-fsm/replay"
)

// One set of concrete application commands drives two generated Go input types.
type command struct {
	kind    string
	part    uint32
	attempt uint64
}
type data struct {
	part    uint32
	attempt uint64
}

func adapter[S, I any, A fmt.Stringer](begin func(uint32) I, ack func(uint32, uint64) I,
	enabled func(S, I) bool, apply func(S, I) (S, []A), view func(S) (string, data),
) replay.Adapter[command, S, data] {
	input := func(c command) I {
		switch c.kind {
		case "Begin":
			return begin(c.part)
		case "Ack":
			return ack(c.part, c.attempt)
		default:
			panic("unknown test command: " + c.kind)
		}
	}
	return replay.Adapter[command, S, data]{
		Restore: func(snapshot []byte) (S, error) {
			var s S
			err := json.Unmarshal(snapshot, &s)
			return s, err
		},
		EnabledInput: func(s S, c command) bool { return enabled(s, input(c)) },
		StepInput: func(s S, c command) (S, []string) {
			result, actions := apply(s, input(c))
			var ids []string
			for _, action := range actions {
				ids = append(ids, action.String())
			}
			return result, ids
		},
		View: view,
	}
}

func checkObservation(t *testing.T, got, want replay.Observation[data]) {
	t.Helper()
	if got.Enabled != want.Enabled || got.State != want.State || got.Data != want.Data || !slices.Equal(got.Actions, want.Actions) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestTypedUpgrade(t *testing.T) {
	left := adapter(om.InputBegin, om.InputAck,
		func(s old.Session, i om.Input) bool { return om.EnabledInput(s.State, s.Data, i) },
		old.Session.Apply, func(s old.Session) (string, data) { return s.State.String(), data{s.Data.Part, s.Data.Attempt} })
	right := adapter(nm.InputBegin, nm.InputAck,
		func(s next.Session, i nm.Input) bool { return nm.EnabledInput(s.State, s.Data, i) },
		next.Session.Apply, func(s next.Session) (string, data) { return s.State.String(), data{s.Data.Part, s.Data.Attempt} })
	same := func(a, b data) bool { return a == b }
	idle, _ := old.Start()
	waiting, _ := idle.Apply(om.InputBegin(42))
	waiting, _ = waiting.Apply(om.InputSent(10))

	run := func(t *testing.T, start old.Session, inputs []command, wantOld []replay.Observation[data], wantDiff *replay.Observation[data]) {
		t.Helper()
		snapshot, err := json.Marshal(start)
		if err != nil {
			t.Fatal(err)
		}
		diff, err := replay.Compare(snapshot, inputs, left, right, same)
		if err != nil {
			t.Fatal(err)
		}

		// Check expected behavior even when both adapters agree.
		s, err := left.Restore(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range inputs {
			enabled := left.EnabledInput(s, c)
			var actions []string
			s, actions = left.StepInput(s, c)
			state, d := left.View(s)
			checkObservation(t, replay.Observation[data]{Enabled: enabled, State: state, Data: d, Actions: actions}, wantOld[i])
		}
		if wantDiff == nil {
			if diff != nil {
				t.Fatalf("unexpected difference: %+v", diff)
			}
			return
		}
		if diff == nil || diff.Index != 0 || diff.Input != inputs[0] {
			t.Fatalf("difference = %+v", diff)
		}
		checkObservation(t, diff.Old, wantOld[0])
		checkObservation(t, diff.New, *wantDiff)
	}

	for _, part := range []uint32{0, 1, 10000, 10001} {
		t.Run(fmt.Sprintf("Begin/%d", part), func(t *testing.T) {
			allowed := replay.Observation[data]{Enabled: true, State: om.StateSendingFresh().String(), Data: data{part, 0}, Actions: []string{om.ActionSendPart().String()}}
			var difference *replay.Observation[data]
			if part == 0 || part == 10001 {
				difference = &replay.Observation[data]{State: om.StateIdleFresh().String(), Data: data{}}
			}
			run(t, idle, []command{{kind: "Begin", part: part}}, []replay.Observation[data]{allowed}, difference)
		})
	}
	t.Run("restore_waiting_and_ack", func(t *testing.T) {
		run(t, waiting, []command{{"Ack", 42, 9}, {"Ack", 42, 10}}, []replay.Observation[data]{
			{State: om.StateAwaitingAckFresh().String(), Data: data{42, 10}},
			{Enabled: true, State: om.StateDoneAfterAwaitingAck().String(), Data: data{42, 10}, Actions: []string{om.ActionCancelTimer().String(), om.ActionCommit().String()}},
		}, nil)
	})
}

func TestGuardOnlyChangeHasNoFiniteWitness(t *testing.T) {
	raw, err := os.ReadFile("witness.json")
	if err != nil {
		t.Fatal(err)
	}
	var w struct {
		Found        *bool
		SharedEvents []string `json:"shared_events"`
	}
	if err := json.Unmarshal(raw, &w); err != nil {
		t.Fatal(err)
	}
	if w.Found == nil || *w.Found || !slices.Contains(w.SharedEvents, om.EventBegin().String()) {
		t.Fatalf("finite witness = %s", raw)
	}
}
