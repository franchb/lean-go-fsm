package recovery_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/franchb/lean-go-fsm/fsmtest"
)

// The application supplies these hooks. The SDK has no process or SQL code.
type call struct {
	id         string
	checkpoint func(string, fsmtest.RecoveryPoint) error
	respond    func(string) error
}

type workerRequest struct {
	Dir, Bug, ID, Event string
	Point               fsmtest.RecoveryPoint
}

// TestRecoveryWorker runs in a child process. Send a reply on the wire as
// soon as the handler issues it, independently of checkpoint messages.
func TestRecoveryWorker(t *testing.T) {
	raw, ok := os.LookupEnv("FSM_RECOVERY_WORKER")
	if !ok {
		return
	}
	var req workerRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatal(err)
	}
	out := json.NewEncoder(os.Stdout)
	c := call{
		id: req.ID,
		checkpoint: func(id string, p fsmtest.RecoveryPoint) error {
			if req.Point != p {
				return nil
			}
			if err := out.Encode(fsmtest.Interruption{ID: id, Point: p}); err != nil {
				return err
			}
			// Keep this exact transaction or delivery paused until killed.
			_, err := io.Copy(io.Discard, os.Stdin)
			if err != nil {
				return err
			}
			return errors.New("parent released worker without killing it")
		},
		respond: func(reply string) error {
			return out.Encode(fsmtest.Interruption{Client: fsmtest.ClientOutcome{Reply: reply}})
		},
	}
	s, err := openService(req.Dir, req.Bug)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	switch req.Event {
	case "Cancel":
		err = s.cancel(c, 7)
	case "Reserve":
		err = s.reserve(c)
	default:
		t.Fatalf("unknown command %q", req.Event)
	}
	if err != nil {
		t.Fatal(err)
	}
	// A normal return without a stop must not count as a successful crash test.
	if err := out.Encode(fsmtest.Interruption{ID: req.ID}); err != nil {
		t.Fatal(err)
	}
}

func interrupt(ctx context.Context, req workerRequest) (fsmtest.Interruption, error) {
	var stop fsmtest.Interruption
	raw, err := json.Marshal(req)
	if err != nil {
		return stop, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRecoveryWorker$")
	cmd.Env = append(os.Environ(), "FSM_RECOVERY_WORKER="+string(raw))
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return stop, err
	}
	defer in.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return stop, err
	}
	if err := cmd.Start(); err != nil {
		return stop, err
	}
	stop, readErr := readStop(stdout)
	if readErr == nil && stop.Point == "" {
		return stop, cmd.Wait()
	}
	killErr := cmd.Process.Kill()
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return stop, ctx.Err()
	}
	if readErr != nil {
		return stop, fmt.Errorf("waiting for %q at %q: %w", req.ID, req.Point, readErr)
	}
	if killErr != nil || waitErr == nil {
		return stop, fmt.Errorf("expected a forced exit, kill=%v wait=%v", killErr, waitErr)
	}
	return stop, nil
}

func readStop(stdout io.Reader) (fsmtest.Interruption, error) {
	var msg fsmtest.Interruption
	d := json.NewDecoder(stdout)
	if err := d.Decode(&msg); err != nil {
		return msg, err
	}
	client := fsmtest.ClientOutcome{Failure: "no reply"}
	if msg.Client.Reply != "" {
		client = msg.Client
		msg = fsmtest.Interruption{}
		if err := d.Decode(&msg); err != nil {
			return msg, err
		}
	}
	msg.Client = client
	return msg, nil
}
