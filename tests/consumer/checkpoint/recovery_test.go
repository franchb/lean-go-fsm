package checkpoint_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	cp "github.com/franchb/lean-go-fsm/checkpoint"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

const stream = "source-7"

// TestCheckpointWorker is a separate reader process. Signal the actual
// boundary and wait there. Both boundaries are between complete file writes.
// This exercises process death, not torn writes or power loss.
func TestCheckpointWorker(t *testing.T) {
	dir := os.Getenv("FSM_CHECKPOINT_DIR")
	if dir == "" {
		return
	}
	r := reopen(t, dir)
	r.pause = func(point fsmtest.RecoveryPoint) {
		if string(point) != os.Getenv("FSM_CHECKPOINT_POINT") {
			return
		}
		stop := fsmtest.Interruption{ID: stream, Point: point}
		if err := json.NewEncoder(os.Stdout).Encode(stop); err != nil {
			t.Fatal(err)
		}
		var buf [1]byte
		os.Stdin.Read(buf[:])
		t.Fatal("worker released before kill")
	}
	r.timeout()
	if err := r.save(cp.ReadyPrefix, true, cp.SaveConfirmed); err != nil {
		t.Fatal(err)
	}
	t.Fatal("requested checkpoint never reached")
}

func interrupt(ctx context.Context, dir string, point fsmtest.RecoveryPoint) (fsmtest.Interruption, error) {
	var stop fsmtest.Interruption
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCheckpointWorker$")
	cmd.Env = append(os.Environ(), "FSM_CHECKPOINT_DIR="+dir, "FSM_CHECKPOINT_POINT="+string(point))
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return stop, err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return stop, err
	}
	if err := cmd.Start(); err != nil {
		return stop, err
	}
	readErr := json.NewDecoder(out).Decode(&stop)
	killErr := cmd.Process.Kill()
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return stop, ctx.Err()
	}
	if readErr != nil {
		return stop, fmt.Errorf("waiting for %q: %w", point, readErr)
	}
	if killErr != nil || waitErr == nil {
		return stop, fmt.Errorf("expected forced exit, kill=%v wait=%v", killErr, waitErr)
	}
	if stop.Client == (fsmtest.ClientOutcome{}) {
		stop.Client = fsmtest.ClientOutcome{Failure: "no reply"}
	}
	return stop, nil
}

func logIDs(tickets []cp.Ticket) []string {
	var ids []string
	for _, ticket := range tickets {
		ids = append(ids, fmt.Sprintf("%c%d", ticket.ID, ticket.Attempt))
	}
	return ids
}

func snapshot(cursor uint64, attempts, confirmed []string, saves string) fsmtest.RecoveryObservation {
	return fsmtest.RecoveryObservation{
		Observation: fsmtest.Observation{State: fmt.Sprint(cursor), Actions: confirmed},
		Attempts:    attempts,
		Details:     map[string]string{"saves": saves},
	}
}

func (r *reader) observe() (fsmtest.RecoveryObservation, error) {
	stored := load[uint64](r.t, r.dir, "cursor")
	if saved, known := r.Saved(); !known || saved != stored {
		return fsmtest.RecoveryObservation{}, fmt.Errorf("reader saved (%d, %t), store %d", saved, known, stored)
	}
	log := load[audit](r.t, r.dir, "audit")
	return snapshot(stored, logIDs(log.Attempts), logIDs(log.Confirmations), fmt.Sprint(log.Saves)), nil
}

func (r *reader) retry(id, event string) (fsmtest.ClientOutcome, error) {
	if id != stream || event != "Poll" {
		return fsmtest.ClientOutcome{}, fmt.Errorf("unexpected retry %q %q", id, event)
	}
	cursor, _ := r.Saved()
	var remaining []cp.Occurrence
	for _, o := range []cp.Occurrence{a, b, c} {
		if o.Position > cursor {
			remaining = append(remaining, o)
		}
	}
	start := len(load[audit](r.t, r.dir, "audit").Attempts)
	r.poll(remaining...)
	for _, ticket := range load[audit](r.t, r.dir, "audit").Attempts[start:] {
		r.reply(ticket, cp.Confirmed)
	}
	if err := r.save(cp.ReadyPrefix, true, cp.SaveConfirmed); err != nil {
		return fsmtest.ClientOutcome{}, err
	}
	return fsmtest.ClientOutcome{Reply: "saved"}, nil
}

func TestCheckpointRestart(t *testing.T) {
	for _, tc := range []struct {
		point  fsmtest.RecoveryPoint
		cursor uint64
		replay []string
	}{
		{beforeSave, initial, []string{"A4", "B5", "C6"}},
		{afterSave, 10, []string{"B4", "C5"}},
	} {
		t.Run(string(tc.point), func(t *testing.T) {
			dir := setup(t)
			r := reopen(t, dir)
			attempts, receipts := []string{"A1", "B2", "C3"}, []string{"A1", "C3"}
			scenario := fsmtest.RecoveryCase{
				ID: stream, Event: "Poll", Point: tc.point,
				Initial:     snapshot(initial, nil, nil, "[]"),
				Interrupted: fsmtest.ClientOutcome{Failure: "no reply"},
				Reopened:    snapshot(tc.cursor, attempts, receipts, "[10]"),
				Retried:     fsmtest.ClientOutcome{Reply: "saved"},
				Final:       snapshot(30, append(attempts, tc.replay...), append(receipts, tc.replay...), "[10 30]"),
			}
			err := fsmtest.CheckRecovery(scenario, fsmtest.RecoveryAdapter{
				Observe: func() (fsmtest.RecoveryObservation, error) { return r.observe() },
				Interrupt: func(id, event string, point fsmtest.RecoveryPoint) (fsmtest.Interruption, error) {
					return interrupt(t.Context(), dir, point)
				},
				Restart: func() error { r = reopen(t, dir); return nil },
				Retry:   func(id, event string) (fsmtest.ClientOutcome, error) { return r.retry(id, event) },
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
