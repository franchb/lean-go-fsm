package consumer_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/upload"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func roundTripUpload(t *testing.T, session upload.Session) upload.Session {
	t.Helper()
	data, err := json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	var restored upload.Session
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if restored != session {
		t.Fatalf("upload JSON round trip = %+v, want %+v", restored, session)
	}
	return restored
}

func originalAndRestored(t *testing.T, session upload.Session) []upload.Session {
	t.Helper()
	return []upload.Session{session, roundTripUpload(t, session)}
}

func TestEnabledInputAcrossRestore(t *testing.T) {
	s, _ := upload.Start()
	s, _ = s.Apply(machine.InputBegin(42))
	s, _ = s.Apply(machine.InputSent(10))
	s, _ = s.Apply(machine.InputPause())
	s, _ = s.Apply(machine.InputResume(11))
	for _, session := range originalAndRestored(t, s) {
		for _, tc := range []struct {
			input machine.Input
			want  bool
		}{
			{machine.InputAck(42, 11), true}, {machine.InputAck(42, 10), false},
			{machine.InputAck(43, 11), false}, {machine.InputTimeout(11), true},
			{machine.InputTimeout(10), false}, {machine.InputResume(12), false},
			{machine.InputPause(), true}, {machine.InputCancel(), true},
		} {
			if got := machine.EnabledInput(session.State, session.Data, tc.input); got != tc.want {
				t.Errorf("EnabledInput(%v, %v, %v) = %v, want %v", session.State, session.Data, tc.input, got, tc.want)
			}
		}
	}
}

func TestEnabledEventsAcrossRestore(t *testing.T) {
	s, _ := upload.Start()
	check := func(want ...machine.Event) {
		t.Helper()
		for _, session := range originalAndRestored(t, s) {
			got := machine.EnabledEvents(session.State)
			if !slices.Equal(got, want) {
				t.Errorf("EnabledEvents(%v) = %v, want %v", session.State, got, want)
			}
		}
	}
	check(machine.EventBegin(), machine.EventCancel())
	s, _ = s.Apply(machine.InputBegin(42))
	check(machine.EventSent(), machine.EventPause(), machine.EventCancel())
	s, _ = s.Apply(machine.InputSent(10))
	check(machine.EventAck(), machine.EventTimeout(), machine.EventPause(), machine.EventCancel())
	s, _ = s.Apply(machine.InputPause())
	check(machine.EventResume(), machine.EventCancel())
	s, _ = s.Apply(machine.InputCancel())
	check()
}

func TestInStateAcrossRestore(t *testing.T) {
	s, _ := upload.Start()
	nodes := []machine.Node{machine.NodeLive(), machine.NodeIdle(), machine.NodeTransfer(), machine.NodePart(), machine.NodeSending(),
		machine.NodeAwaitingAck(), machine.NodePaused(), machine.NodeDone(), machine.NodeCancelled()}
	check := func(active ...machine.Node) {
		t.Helper()
		for _, session := range originalAndRestored(t, s) {
			for _, node := range nodes {
				if got, want := machine.InState(session.State, node), slices.Contains(active, node); got != want {
					t.Errorf("InState(%v, %v) = %v, want %v", session.State, node, got, want)
				}
			}
		}
	}
	check(machine.NodeLive(), machine.NodeIdle())
	s, _ = s.Apply(machine.InputBegin(42))
	check(machine.NodeLive(), machine.NodeTransfer(), machine.NodePart(), machine.NodeSending())
	s, _ = s.Apply(machine.InputSent(10))
	check(machine.NodeLive(), machine.NodeTransfer(), machine.NodePart(), machine.NodeAwaitingAck())
	s, _ = s.Apply(machine.InputPause())
	check(machine.NodeLive(), machine.NodePaused())
	s, _ = s.Apply(machine.InputResume(11))
	check(machine.NodeLive(), machine.NodeTransfer(), machine.NodePart(), machine.NodeAwaitingAck())
	s, _ = s.Apply(machine.InputAck(42, 11))
	check(machine.NodeDone())
}

func TestRestartPausedUpload(t *testing.T) {
	s, _ := upload.Start()
	s, _ = s.Apply(machine.InputBegin(42))
	s, _ = s.Apply(machine.InputSent(10))
	s, _ = s.Apply(machine.InputPause())
	restored := roundTripUpload(t, s)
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

func TestDeepHistoryAcrossRestore(t *testing.T) {
	s, _ := upload.Start()
	s, _ = s.Apply(machine.InputBegin(42))
	waiting, _ := s.Apply(machine.InputSent(10))
	sending, _ := waiting.Apply(machine.InputTimeout(10))

	// Both sessions carry the same part and attempt. Only the saved leaf distinguishes their resumes.
	for _, tc := range []struct {
		name   string
		from   upload.Session
		leaf   machine.Node
		action machine.Action
	}{
		{"sending", sending, machine.NodeSending(), machine.ActionSendPart()},
		{"awaiting acknowledgement", waiting, machine.NodeAwaitingAck(), machine.ActionArmTimer()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paused, _ := tc.from.Apply(machine.InputPause())
			restored := roundTripUpload(t, paused)
			if !machine.InState(restored.State, machine.NodePaused()) {
				t.Fatalf("restored state = %v, want Paused", restored.State)
			}
			next, data, effects := machine.StepEffects(restored.State, restored.Data, machine.InputResume(11))
			wantData := machine.Data{Part: 42, Attempt: 11}
			wantEffects := []machine.Effect{{Kind: tc.action, Payload: wantData}}
			if !machine.InState(next, machine.NodePart()) || !machine.InState(next, tc.leaf) ||
				data != wantData || !slices.Equal(effects, wantEffects) {
				t.Fatalf("resume = %v %+v %v, want leaf %v and effects %v", next, data, effects, tc.leaf, wantEffects)
			}
		})
	}
}
