package consumer_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/childwork"
	model "github.com/franchb/lean-go-fsm/childwork/machine"
)

// The scanner keeps the key received at start, even when reporting after cancel.
type fakeScanner struct {
	Started, Canceled []childwork.Key
}

func (w *fakeScanner) Start(_ context.Context, key childwork.Key) error {
	w.Started = append(w.Started, key)
	return nil
}

func (w *fakeScanner) Cancel(_ context.Context, key childwork.Key) error {
	w.Canceled = append(w.Canceled, key)
	return nil
}

func (w *fakeScanner) success(job int) childwork.Result {
	return childwork.Result{Key: w.Started[job], Success: true}
}

// This service owns a child only while its document is in Scanning.
type scanWorkflow struct {
	Phase string
	Child childwork.Session
}

func (w *scanWorkflow) move(phase string) []childwork.Intent {
	next, effects := w.Child.OnTransition(w.Phase == "Scanning", phase == "Scanning")
	w.Phase, w.Child = phase, next
	return effects
}

func TestScanIgnoresRetiredResultsAfterRestart(t *testing.T) {
	const restart = "LEAN_GO_FSM_TEST_SCAN_RESTART"
	if dir := os.Getenv(restart); dir != "" {
		finishRestoredScan(t, dir)
		return
	}
	parent := scanWorkflow{Phase: "Queued", Child: childwork.New("document/42")}
	var worker fakeScanner
	adapter := childwork.Adapter{Worker: &worker, Notify: func(context.Context, childwork.Result) error {
		t.Fatal("unexpected parent completion before restart")
		return nil
	}}
	for range 7 {
		deliverScanEffects(t, adapter, parent.move("Scanning"))
		deliverScanEffects(t, adapter, parent.move("Queued"))
	}
	deliverScanEffects(t, adapter, parent.move("Scanning"))
	if len(worker.Started) != 8 || len(worker.Canceled) != 7 ||
		worker.Canceled[6] != (childwork.Key{Instance: parent.Child.Instance, Attempt: 7}) ||
		worker.Started[7] != (childwork.Key{Instance: parent.Child.Instance, Attempt: 8}) {
		t.Fatalf("unexpected scan attempts before restart: %+v", worker)
	}

	dir := t.TempDir()
	for name, value := range map[string]any{"parent.json": parent, "worker.json": worker} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestScanIgnoresRetiredResultsAfterRestart$")
	child.Env = append(os.Environ(), restart+"="+dir)
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("restarted scan service: %v\n%s", err, out)
	}
}

func finishRestoredScan(t *testing.T, dir string) {
	t.Helper()
	var parent scanWorkflow
	var worker fakeScanner
	for name, value := range map[string]any{"parent.json": &parent, "worker.json": &worker} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, value); err != nil {
			t.Fatal(err)
		}
	}
	if parent.Phase != "Scanning" || parent.Child.State != model.StateRunning() || parent.Child.Attempt != 8 {
		t.Fatalf("restored workflow = %+v", parent)
	}
	var notifications []childwork.Result
	adapter := childwork.Adapter{Worker: &worker, Notify: func(_ context.Context, r childwork.Result) error {
		notifications = append(notifications, r)
		if effects := parent.move("Complete"); len(effects) != 0 {
			t.Fatalf("leaving Scanning after consumption emitted %v", effects)
		}
		return nil
	}}
	for i, job := range []int{6, 7, 7} {
		next, effects := parent.Child.Report(worker.success(job))
		if i != 1 && (next != parent.Child || len(effects) != 0) {
			t.Fatalf("stale or duplicate report changed the session: %+v, %v", next, effects)
		}
		parent.Child = next
		deliverScanEffects(t, adapter, effects)
	}
	if parent.Phase != "Complete" || parent.Child.State != model.StateSucceeded() || parent.Child.Attempt != 8 || len(worker.Started) != 8 ||
		len(worker.Canceled) != 8 || worker.Canceled[7] != worker.Started[7] ||
		!slices.Equal(notifications, []childwork.Result{worker.success(7)}) {
		t.Fatalf("after result delivery: session=%+v worker=%+v parent=%v", parent, worker, notifications)
	}
}

func deliverScanEffects(t *testing.T, adapter childwork.Adapter, effects []childwork.Intent) {
	t.Helper()
	wire, err := json.Marshal(effects)
	if err != nil {
		t.Fatal(err)
	}
	var committed []childwork.Intent
	if err := json.Unmarshal(wire, &committed); err != nil {
		t.Fatal(err)
	}
	for _, e := range committed {
		if err := adapter.Deliver(t.Context(), e); err != nil {
			t.Fatalf("deliver %s for %+v: %v", e.Action, e.Key, err)
		}
	}
}
