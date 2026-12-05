package upgrade_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/upload"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

// Run in a process linked against v0.1.0-alpha.22, before switching modules.
func TestWriteWaiting(t *testing.T) {
	const attempt = 1<<53 + 17
	s, _ := upload.Start()
	s, _ = s.Apply(machine.InputBegin(42))
	s, _ = s.Apply(machine.InputSent(attempt - 1))
	s, _ = s.Apply(machine.InputPause())
	s, _ = s.Apply(machine.InputResume(attempt))
	if s.State.String() != machine.StateAwaitingAckAfterAwaitingAck().String() {
		t.Fatal("expected waiting state with shallow history", s.State)
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("waiting.json", b, 0600); err != nil {
		t.Fatal(err)
	}
}
