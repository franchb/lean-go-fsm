package upload_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/upload"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

type event struct {
	text  string
	input machine.Input
}

func begin(part uint32) event { return event{fmt.Sprintf("begin %d", part), machine.InputBegin(part)} }
func sent(attempt uint64) event {
	return event{fmt.Sprintf("sent %d", attempt), machine.InputSent(attempt)}
}
func ack(part uint32, attempt uint64) event {
	return event{fmt.Sprintf("ack %d %d", part, attempt), machine.InputAck(part, attempt)}
}
func timeout(attempt uint64) event {
	return event{fmt.Sprintf("timeout %d", attempt), machine.InputTimeout(attempt)}
}
func resume(attempt uint64) event {
	return event{fmt.Sprintf("resume %d", attempt), machine.InputResume(attempt)}
}

var pause = event{"pause", machine.InputPause()}
var cancel = event{"cancel", machine.InputCancel()}

func restore(t *testing.T, s upload.Session) upload.Session {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var restored upload.Session
	if err := json.Unmarshal(data, &restored); err != nil || restored != s {
		t.Fatalf("restore %s: %v, %v", data, restored, err)
	}
	return restored
}

func observation(s upload.Session, actions []machine.Action) string {
	fields := []string{strings.TrimPrefix(s.State.String(), "Upload.State."), strconv.FormatUint(uint64(s.Data.Part), 10), strconv.FormatUint(s.Data.Attempt, 10)}
	for _, a := range actions {
		fields = append(fields, strings.TrimPrefix(a.String(), "Upload.Action."))
	}
	return strings.Join(fields, " ")
}

var resumeTrace = []event{begin(7), sent(10), pause, resume(11), timeout(10), ack(7, 10), ack(8, 11), ack(7, 11), ack(7, 11)}
var retryTrace = []event{begin(42), sent(1), timeout(1), sent(2), timeout(1), pause, resume(2), resume(3), cancel, ack(42, 3)}
var sendingTrace = []event{begin(^uint32(0)), pause, resume(1), sent(^uint64(0)), timeout(1), ack(^uint32(0), ^uint64(0))}

func compareAtCuts(t *testing.T, events []event, want []string) {
	t.Helper()
	for cut := 0; cut <= len(events); cut++ {
		session, actions := upload.Start()
		if got := observation(session, actions); got != want[0] {
			t.Fatal(got, want[0])
		}
		for i, e := range events {
			if i == cut {
				session = restore(t, session)
			}
			session, actions = session.Apply(e.input)
			if got := observation(session, actions); got != want[i+1] {
				t.Fatalf("cut %d, step %d (%s): got %s, Lean %s", cut, i, e.text, got, want[i+1])
			}
		}
		if cut == len(events) {
			restore(t, session)
		}
	}
}

func TestResumeAtEveryBoundary(t *testing.T) {
	for i, events := range [][]event{resumeTrace, retryTrace, sendingTrace} {
		b, err := os.ReadFile(filepath.Join("testdata", fmt.Sprintf("trace%d.txt", i)))
		if err != nil {
			t.Fatal(err)
		}
		rows := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(rows) != len(events)+1 {
			t.Fatalf("trace %d has %d rows", i, len(rows))
		}
		compareAtCuts(t, events, rows)
	}
}

func TestIncompleteSnapshotIsAtomic(t *testing.T) {
	s, _ := upload.Start()
	s, _ = s.Apply(machine.InputBegin(17))
	before := s
	for _, bad := range []string{`{}`, `{"part":17,"attempt":0}`, `{"control":{},"part":17,"attempt":0}`, `{"control":{"version":1,"machine":"Upload","state":"Upload.State.IdleFresh"},"part":0}`} {
		if err := json.Unmarshal([]byte(bad), &s); err == nil || s != before {
			t.Errorf("accepted %s or mutated session", bad)
		}
	}
}

func FuzzStep(f *testing.F) {
	f.Add([]byte{0, 1, 4, 5, 3, 2, 6})
	f.Add([]byte{0, 1, 3, 1, 2})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, input []byte) {
		if len(input) > 32 {
			input = input[:32]
		}
		session, actions := upload.Start()
		got := []string{observation(session, actions)}
		var commands bytes.Buffer
		for i, v := range input {
			part := session.Data.Part
			token := session.Data.Attempt
			switch (v / 7) % 3 {
			case 1:
				part++
				token++
			case 2:
				part--
				token--
			}
			options := [...]event{begin(uint32(v)), sent(uint64(i + 1)), ack(part, token), timeout(token), pause, resume(uint64(i + 1)), cancel}
			e := options[v%7]
			commands.WriteString(e.text + "\n")
			if v&1 == 0 {
				session = restore(t, session)
			}
			session, actions = session.Apply(e.input)
			got = append(got, observation(session, actions))
		}
		oracle := os.Getenv("UPLOAD_ORACLE")
		if oracle == "" {
			return
		} // Standalone Go consumers still exercise snapshot round trips.
		cmd := exec.Command(oracle)
		cmd.Stdin = &commands
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("Lean oracle: %v: %s", err, b)
		}
		want := strings.Split(strings.TrimSpace(string(b)), "\n")
		if !slices.Equal(got, want) {
			t.Fatalf("inputs %x\nGo %q\nLean %q", input, got, want)
		}
	})
}
