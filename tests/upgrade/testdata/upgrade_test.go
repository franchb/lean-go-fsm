package upgrade_test

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	candidate "example.org/upload-upgrade/revised"
	next "example.org/upload-upgrade/revised/machine"
	"github.com/franchb/lean-go-fsm/examples/upload"
	old "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func snapshot(t *testing.T, session upload.Session) []byte {
	t.Helper()
	data, err := json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func requireLine(t *testing.T, line string) {
	t.Helper()
	report, err := os.ReadFile("report.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(strings.Split(string(report), "\n"), line) {
		t.Fatalf("missing diff line %q in:\n%s", line, report)
	}
}

func TestPausedAcknowledgementSpansUpgrade(t *testing.T) {
	previous, _ := upload.Start()
	previous, _ = previous.Apply(old.InputBegin(42))
	previous, _ = previous.Apply(old.InputSent(10))
	previous, _ = previous.Apply(old.InputPause())
	if previous.State != old.StatePausedAfterAwaitingAck() {
		t.Fatal(previous)
	}
	var restored candidate.Session
	if err := json.Unmarshal(snapshot(t, previous), &restored); err != nil {
		t.Fatal(err)
	}
	if restored.State != next.StatePausedAfterAwaitingAck() || restored.Data != (next.Data{Part: 42, Attempt: 10}) {
		t.Fatalf("restored %+v", restored)
	}
	before, oldActions := previous.Apply(old.InputResume(11))
	after, newActions := restored.Apply(next.InputResume(11))
	if before.State != old.StateAwaitingAckAfterAwaitingAck() || !slices.Equal(oldActions, []old.Action{old.ActionArmTimer()}) {
		t.Fatalf("old resume: %+v, %v", before, oldActions)
	}
	if after.State != next.StateSendingAfterAwaitingAck() || !slices.Equal(newActions, []next.Action{next.ActionSendPart()}) || after.Data != (next.Data{Part: 42, Attempt: 11}) {
		t.Fatalf("new resume: %+v, %v", after, newActions)
	}
	source, event := previous.State.String(), old.EventResume().String()
	requireLine(t, fmt.Sprintf("target %q on %q: %q -> %q", source, event, before.State.String(), after.State.String()))
	requireLine(t, fmt.Sprintf("actions %q on %q: %q -> %q", source, event, oldActions, newActions))
}

func TestRenamedPausedStateNeedsMigration(t *testing.T) {
	previous, _ := upload.Start()
	previous, _ = previous.Apply(old.InputBegin(42))
	previous, _ = previous.Apply(old.InputPause())
	if previous.State != old.StatePausedAfterSending() {
		t.Fatal(previous)
	}
	session, _ := candidate.Start()
	initial := session
	err := json.Unmarshal(snapshot(t, previous), &session)
	if err == nil || !strings.Contains(err.Error(), previous.State.String()) || session != initial {
		t.Fatalf("restore renamed state: session=%v err=%v", session, err)
	}
	requireLine(t, fmt.Sprintf("- state %q", previous.State.String()))
	requireLine(t, fmt.Sprintf("+ state %q", next.StateSuspendedAfterSending().String()))
}
