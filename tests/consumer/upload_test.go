package consumer_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/upload"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func TestRestartPausedUpload(t *testing.T) {
	s, _ := upload.Start()
	s, _ = s.Apply(machine.InputBegin(42))
	s, _ = s.Apply(machine.InputSent(10))
	s, _ = s.Apply(machine.InputPause())
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var restored upload.Session
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	resumed, actions := restored.Apply(machine.InputResume(11))
	if !slices.Equal(actions, []machine.Action{machine.ActionArmTimer()}) || resumed.Data.Part != 42 {
		t.Fatalf("resume %v %v", resumed, actions)
	}
	for _, late := range []machine.Input{machine.InputTimeout(10), machine.InputAck(42, 10)} {
		next, actions := resumed.Apply(late)
		if next != resumed || len(actions) != 0 {
			t.Fatalf("stale input changed upload: %v %v", next, actions)
		}
	}
	done, actions := resumed.Apply(machine.InputAck(42, 11))
	if !slices.Equal(actions, []machine.Action{machine.ActionCancelTimer(), machine.ActionCommit()}) {
		t.Fatalf("commit actions: %v", actions)
	}
	if next, actions := done.Apply(machine.InputAck(42, 11)); next != done || len(actions) != 0 {
		t.Fatal("duplicate acknowledgement committed again")
	}
}
