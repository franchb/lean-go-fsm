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
	conn "github.com/franchb/lean-go-fsm/examples/connection/machine"
	"github.com/franchb/lean-go-fsm/examples/upload"
	old "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func snapshot(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readFixture(t *testing.T, file string) []byte {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func requireLine(t *testing.T, line string) {
	t.Helper()
	report := readFixture(t, "report.txt")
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
	save(t, "retained-snapshot.json", previous)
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
	previous, _ = previous.Apply(old.InputSent(9))
	previous, _ = previous.Apply(old.InputTimeout(9))
	previous, _ = previous.Apply(old.InputPause())
	if previous.State != old.StatePausedAfterSending() {
		t.Fatal(previous)
	}
	save(t, "upload-snapshot.json", previous)
	resumed, actions := previous.Apply(old.InputResume(10))
	if resumed.State != old.StateSendingAfterSending() || !slices.Equal(actions, []old.Action{old.ActionSendPart()}) {
		t.Fatalf("old upload resume: %v, %v", resumed, actions)
	}
	save(t, "upload-step.json", []string{resumed.State.String(), actions[0].String()})
	session, _ := candidate.Start()
	initial := session
	err := json.Unmarshal(snapshot(t, previous), &session)
	if err == nil || !strings.Contains(err.Error(), previous.State.String()) || session != initial {
		t.Fatalf("restore renamed state: session=%v err=%v", session, err)
	}
	requireLine(t, fmt.Sprintf("- state %q", previous.State.String()))
	requireLine(t, fmt.Sprintf("+ state %q", next.StateSuspendedAfterSending().String()))
}

func save(t *testing.T, name string, value any) {
	t.Helper()
	if err := os.WriteFile(name, snapshot(t, value), 0600); err != nil {
		t.Fatalf("write baseline %s: %v", name, err)
	}
}

func TestSaveFlatConnectionForUpgrade(t *testing.T) {
	s, actions := conn.Step(conn.Initial(), conn.EventConnect())
	if s != conn.StateConnecting() || !slices.Equal(actions, []conn.Action{conn.ActionDial()}) {
		t.Fatalf("connect: %v, %v", s, actions)
	}
	save(t, "connection-snapshot.json", s)
	next, actions := conn.Step(s, conn.EventReady())
	if next != conn.StateOpen() || !slices.Equal(actions, []conn.Action{conn.ActionOpen()}) {
		t.Fatalf("ready: %v, %v", next, actions)
	}
	save(t, "connection-step.json", []string{next.String(), actions[0].String()})
}
