package consumer_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/franchb/lean-go-fsm/childwork"
	m "github.com/franchb/lean-go-fsm/childwork/machine"
)

func TestScanProgressAfterRestart(t *testing.T) {
	const restart = "FSM_PROGRESS_SNAPSHOT"
	if path := os.Getenv(restart); path != "" {
		wire, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var s childwork.Session
		if err := json.Unmarshal(wire, &s); err != nil {
			t.Fatal(err)
		}
		finishScanProgress(t, s)
		return
	}
	s, started := childwork.New("scan").Begin()
	s = recordProgress(t, s, started[0].Key, 1, 60, true)
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "worker.json")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestScanProgressAfterRestart$")
	cmd.Env = append(os.Environ(), restart+"="+path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("restarted scan: %v\n%s", err, out)
	}
}

func recordProgress(t *testing.T, s childwork.Session, key childwork.Key, seq, completed uint64, accepted bool) childwork.Session {
	t.Helper()
	p := childwork.Progress{Sequence: seq, Completed: completed}
	next, effects := s.ReportProgress(childwork.ProgressReport{Key: key, Progress: p})
	want := s
	if accepted {
		want.Progress = p
	}
	if next != want || len(effects) != 0 {
		t.Fatalf("progress %+v from %+v = %+v, %v; want %+v", p, key, next, effects, want)
	}
	return next
}

func finishScanProgress(t *testing.T, s childwork.Session) {
	t.Helper()
	a := childwork.Key{Instance: "scan", Attempt: 1}
	if s.Instance != a.Instance || s.Attempt != a.Attempt || s.State != m.StateRunning() || s.Progress != (childwork.Progress{Sequence: 1, Completed: 60}) {
		t.Fatalf("restored A: %+v", s)
	}
	s = recordProgress(t, s, a, 1, 60, false)
	s = recordProgress(t, s, a, 1, 99, false)
	s, canceled := s.Cancel()
	if len(canceled) != 1 || canceled[0].Key != a {
		t.Fatal(canceled)
	}
	s = recordProgress(t, s, a, 9, 999, false)
	s, started := s.Begin()
	if s.Progress != (childwork.Progress{}) || len(started) != 1 || started[0].Attempt != 2 {
		t.Fatal(s, started)
	}
	b := started[0].Key
	s = recordProgress(t, s, b, 1, 5, true)
	s = recordProgress(t, s, b, 4, 40, true)
	s = recordProgress(t, s, a, 5, 500, false)
	s = recordProgress(t, s, childwork.Key{Instance: "other", Attempt: b.Attempt}, 6, 600, false)
	s = recordProgress(t, s, b, 3, 30, false)
	s = recordProgress(t, s, b, 4, 41, false)
	if changed, fx := s.Report(childwork.Result{Key: a, Success: true}); changed != s || len(fx) != 0 {
		t.Fatal(changed, fx)
	}
	done, fx := s.Report(childwork.Result{Key: b, Success: true})
	if done.State != m.StateSucceeded() || done.Progress != s.Progress || len(fx) != 2 || fx[0].Key != b || fx[1].Key != b ||
		fx[0].Action != m.ActionCancelChild().String() || fx[1].Action != m.ActionParentSucceeded().String() {
		t.Fatal(done, fx)
	}
	recordProgress(t, done, b, 5, 50, false)
}
