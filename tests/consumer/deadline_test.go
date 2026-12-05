package consumer_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/deadline"
	"github.com/franchb/lean-go-fsm/examples/connection"
	model "github.com/franchb/lean-go-fsm/examples/connection/machine"
)

type handshakeCheckpoint struct {
	Session connection.Session
	Old     deadline.Token
	Current deadline.Token
	Due     uint64
}

func TestHandshakeDeadlineAfterRestart(t *testing.T) {
	const restart = "LEAN_GO_FSM_HANDSHAKE_SNAPSHOT"
	if path := os.Getenv(restart); path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var saved handshakeCheckpoint
		if err := json.Unmarshal(b, &saved); err != nil {
			t.Fatal(err)
		}
		checkRestoredHandshake(t, saved)
		return
	}

	var now uint64 = 100
	s := connection.New("conn/42")
	dispatch := func(event model.Event) {
		t.Helper()
		var err error
		s, _, err = s.Dispatch(event, now)
		if err != nil {
			t.Fatal(err)
		}
	}
	dispatch(model.EventConnect())
	dispatch(model.EventReady())
	dispatch(model.EventRestartHandshake())
	first, _, _ := s.Handshake.Pending()
	now = 105
	dispatch(model.EventRestartHandshake()) // exit and re-enter the same active leaf
	old, due, armed := s.Handshake.Pending()
	if !armed || old.Activation != first.Activation+1 || due != 115 {
		t.Fatalf("same-leaf re-entry: %v due %d, armed %v", old, due, armed)
	}
	dispatch(model.EventReady())
	if _, _, armed := s.Handshake.Pending(); armed || s.State != model.StateOpen() {
		t.Fatal("leaving the handshake did not cancel the deadline")
	}
	now = 110
	dispatch(model.EventRestartHandshake())
	current, due, armed := s.Handshake.Pending()
	if !armed || current.Activation != old.Activation+1 || due != 120 {
		t.Fatalf("new handshake: %v due %d, armed %v", current, due, armed)
	}

	b, err := json.Marshal(handshakeCheckpoint{s, old, current, due})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "connection.json")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestHandshakeDeadlineAfterRestart$")
	cmd.Env = append(os.Environ(), restart+"="+path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("restarted worker: %v\n%s", err, out)
	}
}

func checkRestoredHandshake(t *testing.T, saved handshakeCheckpoint) {
	t.Helper()
	// Deterministic clock ticks are seconds on the same timeline across both workers.
	for _, when := range []struct {
		name  string
		first uint64
	}{{"at deadline", saved.Due}, {"after outage", saved.Due + 60}} {
		t.Run(when.name, func(t *testing.T) {
			s := saved.Session
			token, due, armed := s.Handshake.Pending()
			if !armed || token != saved.Current || due != 120 || due != saved.Due {
				t.Fatalf("restored %v due %d, armed %v", token, due, armed)
			}
			timeouts := 0
			deliver := func(token deadline.Token, now uint64, wantTimeout bool) {
				t.Helper()
				next, actions, err := s.Deliver(token, now)
				if err != nil {
					t.Fatal(err)
				}
				for _, action := range actions {
					if action == model.ActionBeginClose() {
						timeouts++
					}
				}
				if wantTimeout {
					if s.State != model.StateHandshaking() || next.State != model.StateClosing() ||
						!slices.Equal(actions, []model.Action{model.ActionCancelHandshakeTimer(), model.ActionBeginClose()}) {
						t.Fatalf("accepted timeout at %d: %v -> %v, %v", now, s.State, next.State, actions)
					}
				} else if next != s || len(actions) != 0 {
					t.Fatalf("unexpected transition for %v at %d: %v, %v", token, now, next, actions)
				}
				s = next
			}
			deliver(saved.Old, due-1, false) // the old activation is already due
			deliver(token, due-1, false)
			deliver(saved.Old, when.first, false)
			deliver(deadline.Token{Owner: "conn/99/handshake", Activation: token.Activation}, when.first, false)
			deliver(token, when.first, true)
			deliver(token, when.first, false)
			deliver(token, when.first+1, false)
			if _, _, armed := s.Handshake.Pending(); armed || timeouts != 1 {
				t.Fatalf("after delivery: armed %v, timeouts %d", armed, timeouts)
			}
		})
	}
}
