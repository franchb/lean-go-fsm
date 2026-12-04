package upgrade_test

import (
	"encoding/json"
	"slices"
	"testing"

	revised "example.org/typed-upgrade/revised"
	rm "example.org/typed-upgrade/revised/machine"
	"github.com/franchb/lean-go-fsm/examples/upload"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
	"github.com/franchb/lean-go-fsm/replay"
)

type data struct {
	part    uint32
	attempt uint64
}
type effect struct {
	kind string
	args data
}

func restore[S any](b []byte) (S, error) {
	var session S
	err := json.Unmarshal(b, &session)
	return session, err
}

func TestReplayEffectArgumentChange(t *testing.T) {
	start, _ := upload.Start()
	start, _ = start.Apply(m.InputBegin(42))
	snapshot, err := json.Marshal(start)
	if err != nil {
		t.Fatal(err)
	}
	// A delayed Sent(0) is ignored. Sent(7) then produces the same action name in both builds.
	old := replay.EffectAdapter[uint64, upload.Session, data, effect]{
		Restore: restore[upload.Session],
		EnabledInput: func(s upload.Session, attempt uint64) bool {
			return m.EnabledInput(s.State, s.Data, m.InputSent(attempt))
		},
		View: func(s upload.Session) (string, data) { return s.State.String(), data{s.Data.Part, s.Data.Attempt} },
		StepInput: func(s upload.Session, attempt uint64) (upload.Session, []effect) {
			state, after, fx := m.StepEffects(s.State, s.Data, m.InputSent(attempt))
			next := upload.Session{State: state, Data: after}
			var out []effect
			for _, f := range fx {
				out = append(out, effect{f.Kind.String(), data{f.Payload.Part, f.Payload.Attempt}})
			}
			return next, out
		},
	}
	candidate := replay.EffectAdapter[uint64, revised.Session, data, effect]{
		Restore: restore[revised.Session],
		EnabledInput: func(s revised.Session, attempt uint64) bool {
			return rm.EnabledInput(s.State, s.Data, rm.InputSent(attempt))
		},
		View: func(s revised.Session) (string, data) { return s.State.String(), data{s.Data.Part, s.Data.Attempt} },
		StepInput: func(s revised.Session, attempt uint64) (revised.Session, []effect) {
			state, after, fx := rm.StepEffects(s.State, s.Data, rm.InputSent(attempt))
			next := revised.Session{State: state, Data: after}
			var out []effect
			for _, f := range fx {
				out = append(out, effect{f.Kind.String(), data{f.Payload.Part, f.Payload.Attempt}})
			}
			return next, out
		},
	}
	inputs := []uint64{0, 7}
	sameData := func(a, b data) bool { return a == b }
	kinds, err := replay.CompareEffects(snapshot, inputs, old, candidate, sameData, func(a, b effect) bool { return a.kind == b.kind })
	if err != nil || kinds != nil {
		t.Fatalf("kind replay = %+v, %v", kinds, err)
	}
	d, err := replay.CompareEffects(snapshot, inputs, old, candidate, sameData, func(a, b effect) bool { return a == b })
	if err != nil || d == nil {
		t.Fatalf("effect replay = %+v, %v", d, err)
	}
	if d.Index != 1 || d.Input != 7 {
		t.Fatalf("first difference is at index %d with input %v", d.Index, d.Input)
	}
	for _, result := range []replay.EffectObservation[data, effect]{d.Old, d.New} {
		if !result.Enabled || result.State != m.StateAwaitingAckFresh().String() || result.Data != (data{42, 7}) {
			t.Fatalf("unexpected session after Sent(7): %+v", result)
		}
	}
	kind := m.ActionArmTimer().String()
	if !slices.Equal(d.Old.Actions, []effect{{kind, data{42, 7}}}) || !slices.Equal(d.New.Actions, []effect{{kind, data{42, 0}}}) {
		t.Fatalf("timer arguments: %+v", d)
	}
}
