package durable_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/franchb/lean-go-fsm/examples/upload/durable"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func timerCommand(t *testing.T, dir, mode string, at time.Time) *exec.Cmd {
	t.Helper()
	cmd := command(t, "TestTimerWorker", dir, mode)
	cmd.Env = append(cmd.Env, "FSM_UPLOAD_TEST_NOW="+at.Format(time.RFC3339Nano))
	return cmd
}

// TestTimerWorker runs the timer code in a fresh process with a controlled clock.
func TestTimerWorker(t *testing.T) {
	stamp := os.Getenv("FSM_UPLOAD_TEST_NOW")
	if stamp == "" {
		t.Skip("subprocess only")
	}
	now, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		t.Fatal(err)
	}
	scanning := make(chan struct{})
	var once sync.Once
	path := filepath.Join(os.Getenv("FSM_UPLOAD_TEST_DIR"), "upload.db")
	// The parent has already initialized this database. Now is sampled only
	// after FireDue holds its immediate write transaction.
	s, err := durable.OpenWithOptions(path, durable.Options{Now: func() time.Time {
		once.Do(func() { close(scanning) })
		return now
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stopAtBarrier := func() int { fmt.Print(barrier); select {} }
	mode := os.Getenv("FSM_UPLOAD_TEST_MODE")
	switch mode {
	case "before-expiry", "inside-retry", "after-retry":
		if mode == "inside-retry" {
			s.InstallOutboxBarrier(t, "SendPart", stopAtBarrier)
		}
		fired, err := s.FireDue(t.Context())
		if mode == "inside-retry" {
			t.Fatalf("FireDue returned before the in-transaction barrier: %v, %v", fired, err)
		}
		if err != nil || fired != (mode == "after-retry") {
			t.Fatalf("fired=%v, err=%v at %s", fired, err, mode)
		}
		stopAtBarrier()
	case "restart":
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- s.RunTimers(ctx, time.Hour) }()
		select {
		case <-scanning:
		case err := <-done:
			t.Fatalf("timer worker stopped before scanning: %v", err)
		}
		// Opening a second Store takes the SQLite writer lock. When it returns,
		// the startup scan has committed, including when no deadline was due.
		after, err := durable.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		after.Close()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("timer worker returned %v", err)
		}
	default:
		t.Fatalf("unknown timer mode %q", mode)
	}
}

func restartTimers(t *testing.T, dir string, at time.Time) {
	t.Helper()
	if out, err := timerCommand(t, dir, "restart", at).Output(); err != nil {
		t.Fatalf("restart: %v\n%s", err, out)
	}
}

func seedWaiter(t *testing.T, dir string, now *time.Time) *durable.Store {
	t.Helper()
	s, err := durable.OpenWithOptions(filepath.Join(dir, "upload.db"), durable.Options{AckTimeout: time.Minute, Now: func() time.Time { return *now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.Create(t.Context(), "upload"); err != nil {
		t.Fatal(err)
	}
	applyInput(t, s, 0, machine.InputBegin(42))
	applyInput(t, s, 1, machine.InputSent(11))
	return s
}

func applyInput(t *testing.T, s *durable.Store, version int64, input machine.Input) {
	t.Helper()
	if err := s.Apply(t.Context(), "upload", version, input); err != nil {
		t.Fatal(err)
	}
}

func assertRecovery(t *testing.T, s *durable.Store, version int64, node machine.Node, want ...string) {
	t.Helper()
	snap, err := s.Load(t.Context(), "upload")
	if err != nil || snap.Version != version || !machine.InState(snap.Session.State, node) {
		t.Fatalf("recovered snapshot %+v, %v", snap, err)
	}
	var got []string
	for {
		ok, err := s.DeliverNext(t.Context(), "upload", func(_ context.Context, d durable.Delivery) error {
			got = append(got, fmt.Sprintf("%s/%d", d.Kind, d.Data.Attempt))
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("actions %v, want %v", got, want)
	}
}

func TestDeadlineRecovery(t *testing.T) {
	base := time.Unix(100, 17).UTC()
	early := base.Add(59 * time.Second)
	late := early.Add(10 * time.Minute)
	for _, window := range []string{"before-expiry", "inside-retry", "after-retry"} {
		t.Run(window, func(t *testing.T) {
			dir := t.TempDir()
			now := base
			s := seedWaiter(t, dir, &now)
			killAt(t, timerCommand(t, dir, "before-expiry", early))
			if window != "before-expiry" {
				killAt(t, timerCommand(t, dir, window, late))
			}
			restartTimers(t, dir, late)
			restartTimers(t, dir, late)
			assertRecovery(t, s, 3, machine.NodeSending(), "SendPart/0", "ArmTimer/11", "CancelTimer/11", "SendPart/11")
		})
	}
	t.Run("acknowledged", func(t *testing.T) {
		dir := t.TempDir()
		now := base
		s := seedWaiter(t, dir, &now)
		killAt(t, timerCommand(t, dir, "before-expiry", early))
		now = base.Add(time.Minute - time.Nanosecond)
		applyInput(t, s, 2, machine.InputAck(42, 11))
		restartTimers(t, dir, late)
		assertRecovery(t, s, 3, machine.NodeDone(), "SendPart/0", "ArmTimer/11", "CancelTimer/11", "Commit/11")
	})
	t.Run("superseded", func(t *testing.T) {
		dir := t.TempDir()
		now := base
		s := seedWaiter(t, dir, &now)
		now = base.Add(40 * time.Second)
		applyInput(t, s, 2, machine.InputPause())
		now = base.Add(50 * time.Second)
		applyInput(t, s, 3, machine.InputResume(12))
		now = base.Add(time.Minute)
		restartTimers(t, dir, now)
		applyInput(t, s, 4, machine.InputTimeout(11)) // A delayed input from the old attempt.
		assertRecovery(t, s, 5, machine.NodeAwaitingAck(), "SendPart/0", "ArmTimer/11", "CancelTimer/11", "ArmTimer/12")
		restartTimers(t, dir, now.Add(50*time.Second))
		assertRecovery(t, s, 6, machine.NodeSending(), "CancelTimer/12", "SendPart/12")
	})
}

// At the boundary both operations are valid against version two. Whichever
// takes the SQLite writer lock first determines the only committed transition.
func TestAckRacesDueTimeout(t *testing.T) {
	now := time.Unix(100, 0)
	dir := t.TempDir()
	s := seedWaiter(t, dir, &now)
	now = now.Add(time.Minute)
	other, err := durable.OpenWithOptions(filepath.Join(dir, "upload.db"), durable.Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	start := make(chan struct{})
	ack := make(chan error, 1)
	go func() { <-start; ack <- other.Apply(t.Context(), "upload", 2, machine.InputAck(42, 11)) }()
	close(start)
	fired, err := s.FireDue(t.Context())
	ackErr := <-ack
	if err != nil {
		t.Fatal(err)
	}
	if fired {
		if !errors.Is(ackErr, durable.ErrConflict) {
			t.Fatalf("losing acknowledgement returned %v", ackErr)
		}
		assertRecovery(t, s, 3, machine.NodeSending(), "SendPart/0", "ArmTimer/11", "CancelTimer/11", "SendPart/11")
	} else {
		if ackErr != nil {
			t.Fatal(ackErr)
		}
		assertRecovery(t, s, 3, machine.NodeDone(), "SendPart/0", "ArmTimer/11", "CancelTimer/11", "Commit/11")
	}
}
