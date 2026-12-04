package durable_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/upload/durable/internal/receiver"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func TestRestartDeliversCapturedTimerArguments(t *testing.T) {
	dir := t.TempDir()
	s := workerStore(t, dir)
	if err := s.Create(t.Context(), "upload"); err != nil {
		t.Fatal(err)
	}
	applyInput(t, s, 0, m.InputBegin(42))
	applyInput(t, s, 1, m.InputSent(7))
	// Finish SendPart and the first ArmTimer before queuing the restart workload.
	assertRecovery(t, s, 2, m.NodeAwaitingAck(), "SendPart/0", "ArmTimer/7")
	applyInput(t, s, 2, m.InputPause())
	applyInput(t, s, 3, m.InputResume(8))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// A new worker process opens the database and delivers to a separate receipt store.
	want := []string{"upload/3/0 CancelTimer", "upload/4/0 ArmTimer"}
	if got := recoverUpload(t, dir); !slices.Equal(got, want) {
		t.Fatalf("delivery order = %v, want %v", got, want)
	}
	target, err := receiver.Open(filepath.Join(dir, "receiver.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	for i, attempt := range []uint64{7, 8} {
		var raw []byte
		if err := target.QueryRow("SELECT payload FROM receipts WHERE upload_id = 'upload' AND version = ? AND action_index = 0", 3+i).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var data m.Data
		if err := json.Unmarshal(raw, &data); err != nil {
			t.Fatal(err)
		}
		if data != (m.Data{Part: 42, Attempt: attempt}) {
			t.Fatalf("%s delivered %+v", want[i], data)
		}
	}

	restored := workerStore(t, dir)
	applyInput(t, restored, 4, m.InputTimeout(7))
	assertRecovery(t, restored, 5, m.NodeAwaitingAck())
	snap, err := restored.Load(t.Context(), "upload")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Session.Data != (m.Data{Part: 42, Attempt: 8}) {
		t.Fatalf("stale timeout changed data: %+v", snap)
	}
}
