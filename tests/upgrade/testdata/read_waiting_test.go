package upgrade_test

import (
	"os"
	"testing"

	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
	"github.com/franchb/lean-go-fsm/examples/upload/snapshotv2"
)

func TestMigrateWaiting(t *testing.T) {
	const attempt = 1<<53 + 17
	old, err := os.ReadFile("waiting.json")
	if err != nil {
		t.Fatal(err)
	}
	b, err := snapshotv2.Migrate(old)
	if err != nil {
		t.Fatal(err)
	}
	s, err := snapshotv2.Unmarshal(b)
	if err != nil {
		t.Fatal(err)
	}
	wantData := machine.Data{Part: 42, Attempt: attempt}
	if s.State.String() != machine.StateAwaitingAckAfterAwaitingAck().String() || s.Data != wantData {
		t.Fatalf("restored %+v", s)
	}
	stale := machine.InputAck(42, attempt-1)
	if machine.EnabledInput(s.State, s.Data, stale) {
		t.Fatal("stale Ack enabled")
	}
	next, data, effects := machine.StepEffects(s.State, s.Data, stale)
	if next.String() != s.State.String() || data != wantData || len(effects) != 0 {
		t.Fatalf("stale Ack produced %v, %+v, %+v", next, data, effects)
	}
	match := machine.InputAck(42, attempt)
	if !machine.EnabledInput(next, data, match) {
		t.Fatal("matching Ack disabled")
	}
	last, after, effects := machine.StepEffects(next, data, match)
	if last.String() != machine.StateDoneAfterAwaitingAck().String() || after != wantData || len(effects) != 2 {
		t.Fatalf("matching Ack produced %v, %+v, %+v", last, after, effects)
	}
	for i, kind := range []machine.Action{machine.ActionCancelTimer(), machine.ActionCommit()} {
		if effects[i].Kind.String() != kind.String() || effects[i].Payload != wantData {
			t.Fatalf("effect %d = %+v, want %v with %+v", i, effects[i], kind, wantData)
		}
	}
}
