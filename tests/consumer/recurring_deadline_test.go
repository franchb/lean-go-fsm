package consumer_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"testing"

	"github.com/franchb/lean-go-fsm/deadline"
)

func TestRecurringDeadlineAfterRestart(t *testing.T) {
	const worker = "LEAN_GO_FSM_RESTORE_HEARTBEAT"
	rule := deadline.RecurringRule[string, string]{Arm: "start", Cancel: "stop", Period: 10, Tick: "heartbeat"}
	type checkpoint struct {
		Deadline deadline.RecurringSnapshot
		Queued   deadline.Occurrence
	}
	if os.Getenv(worker) == "" {
		s, err := rule.Apply(deadline.NewRecurring("device/42/heartbeat"), []string{"start"}, 100)
		if err != nil {
			t.Fatal(err)
		}
		first, ok := s.Pending()
		if !ok || first.Due != 110 {
			t.Fatalf("first occurrence = %v, pending = %v", first, ok)
		}
		b, err := json.Marshal(checkpoint{s, first})
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRecurringDeadlineAfterRestart$")
		cmd.Env = append(os.Environ(), worker+"=1")
		cmd.Stdin = bytes.NewReader(b)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("restarted heartbeat worker: %v\n%s", err, out)
		}
		return
	}

	var saved checkpoint
	if err := json.NewDecoder(os.Stdin).Decode(&saved); err != nil {
		t.Fatal(err)
	}
	s := saved.Deadline
	now := uint64(137)
	pending := func(due uint64) deadline.Occurrence {
		t.Helper()
		token, ok := s.Pending()
		if !ok || token.Due != due {
			t.Fatalf("pending at %d = %v, %v, want due %d", now, token, ok, due)
		}
		return token
	}
	deliver := func(token deadline.Occurrence, want bool) {
		t.Helper()
		next, event, fired, err := rule.Deliver(s, token, now)
		if err != nil || fired != want || (want && event != "heartbeat") || (!want && (event != "" || next != s)) {
			t.Fatalf("delivery of %v at %d = %v, %q, %v, %v", token, now, next, event, fired, err)
		}
		s = next
	}
	if token := pending(110); token != saved.Queued {
		t.Fatalf("restored %v, worker had scheduled %v", token, saved.Queued)
	}
	rule.Period = 99 // a new configuration applies only on the next entry
	deliver(saved.Queued, true)
	second := pending(140)
	deliver(saved.Queued, false)
	now = 139
	deliver(second, false)
	now = 140
	deliver(saved.Queued, false)
	foreign := second
	foreign.Owner = "device/99/heartbeat"
	deliver(foreign, false)
	deliver(second, true)
	retired := pending(150)

	var err error
	rule.Period = 10
	s, err = rule.Apply(s, []string{"stop", "start"}, now)
	if err != nil {
		t.Fatal(err)
	}
	fresh := pending(150) // same owner and due tick as the cancelled activation
	if fresh.Activation == retired.Activation {
		t.Fatal("owner re-entry reused its activation")
	}
	now = 150
	deliver(saved.Queued, false)
	deliver(retired, false)
	deliver(fresh, true)
	pending(160)
}
