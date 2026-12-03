package consumer_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	upload "example.org/upload-upgrade/revised"
	conn "example.org/upload-upgrade/revised/connection"
	machine "example.org/upload-upgrade/revised/machine"
	"github.com/franchb/lean-go-fsm/migration"
)

func read(t *testing.T, file string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", file))
	if err != nil {
		t.Fatalf("read upgrade fixture %s: %v", file, err)
	}
	return data
}

func migrate(t *testing.T, old, next, renames string, control []byte) []byte {
	t.Helper()
	p, err := migration.New(read(t, old), read(t, next), read(t, renames))
	if err != nil {
		t.Fatal(err)
	}
	data, err := p.Migrate(control)
	if err != nil {
		t.Fatal(err)
	}
	again, err := p.Migrate(data)
	if err != nil || !bytes.Equal(again, data) {
		t.Fatalf("second application: %s, %v", again, err)
	}
	return data
}

func compareStep(t *testing.T, file string, state string, actions []string) {
	t.Helper()
	var old []string
	if err := json.Unmarshal(read(t, file), &old); err != nil {
		t.Fatal(err)
	}
	if got := append([]string{state}, actions...); !slices.Equal(got, old) {
		t.Fatalf("resumed step = %v, alpha.6 = %v", got, old)
	}
}

func TestFlatConnectionRename(t *testing.T) {
	before := read(t, "connection-snapshot.json")
	var s conn.State
	if err := json.Unmarshal(before, &s); err == nil {
		t.Fatal("unexpected raw restore of old ID")
	}
	control := migrate(t, "connection-old.json", "connection-new.json", "connection-renames.json", before)
	if err := json.Unmarshal(control, &s); err != nil || s != conn.StateDialing() {
		t.Fatalf("restore = %v, %v", s, err)
	}
	s, actions := conn.Step(s, conn.EventReady())
	if s != conn.StateOpen() || !slices.Equal(actions, []conn.Action{conn.ActionOpen()}) {
		t.Fatalf("ready = %v, %v", s, actions)
	}
	compareStep(t, "connection-step.json", s.String(), []string{actions[0].String()})
	const want = "rename state \"Connection.State.Connecting\" -> \"Connection.State.Dialing\"\nNo finite-control changes.\n"
	if got := string(read(t, "connection-report.txt")); got != want {
		t.Fatal(got)
	}
}

func TestUploadHistoryRename(t *testing.T) {
	var record map[string]json.RawMessage
	if err := json.Unmarshal(read(t, "upload-snapshot.json"), &record); err != nil {
		t.Fatal(err)
	}
	record["control"] = migrate(t, "old.json", "new.json", "upload-renames.json", record["control"])
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	var session upload.Session
	if err := json.Unmarshal(data, &session); err != nil {
		t.Fatal(err)
	}
	if session.State != machine.StateSuspendedAfterSending() || session.Data != (machine.Data{Part: 42, Attempt: 9}) {
		t.Fatalf("restored %+v", session)
	}
	session, actions := session.Apply(machine.InputResume(10))
	if session.Data != (machine.Data{Part: 42, Attempt: 10}) || !slices.Equal(actions, []machine.Action{machine.ActionSendPart()}) {
		t.Fatalf("resume: %+v, %v", session, actions)
	}
	compareStep(t, "upload-step.json", session.State.String(), []string{actions[0].String()})
}

func TestRetainedStateKeepsIndependentBehaviorChange(t *testing.T) {
	data := read(t, "retained-snapshot.json")
	var record struct{ Control json.RawMessage }
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	control := migrate(t, "old.json", "new.json", "upload-renames.json", record.Control)
	if !bytes.Equal(control, record.Control) {
		t.Fatal("changed a retained ID")
	}
	var session upload.Session
	if err := json.Unmarshal(data, &session); err != nil {
		t.Fatal(err)
	}
	session, actions := session.Apply(machine.InputResume(11))
	if session.State != machine.StateSendingAfterAwaitingAck() || !slices.Equal(actions, []machine.Action{machine.ActionSendPart()}) {
		t.Fatalf("resume: %+v, %v", session, actions)
	}
	report := string(read(t, "upload-report.txt"))
	for _, line := range []string{
		`target "Upload.State.PausedAfterAwaitingAck" on "Upload.Event.Resume": "Upload.State.AwaitingAckAfterAwaitingAck" -> "Upload.State.SendingAfterAwaitingAck"`,
		`actions "Upload.State.PausedAfterAwaitingAck" on "Upload.Event.Resume": ["Upload.Action.ArmTimer"] -> ["Upload.Action.SendPart"]`,
	} {
		if !strings.Contains(report, line+"\n") {
			t.Fatalf("missing %s in %s", line, report)
		}
	}
}
