package durable_test

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/franchb/lean-go-fsm/examples/upload/durable"
	"github.com/franchb/lean-go-fsm/examples/upload/durable/internal/receiver"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func workerStore(t *testing.T, dir string) *durable.Store {
	t.Helper()
	return workerStoreWithOptions(t, dir, durable.Options{})
}

func workerStoreWithOptions(t *testing.T, dir string, opts durable.Options) *durable.Store {
	t.Helper()
	s, err := durable.OpenWithOptions(filepath.Join(dir, "upload.db"), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

const barrier = "worker reached crash point\n"

// TestUploadWorker is the subprocess entry point for both crash and recovery.
func TestUploadWorker(t *testing.T) {
	mode := os.Getenv("FSM_UPLOAD_TEST_MODE")
	if mode == "" {
		t.Skip("subprocess only")
	}
	dir := os.Getenv("FSM_UPLOAD_TEST_DIR")
	ctx := t.Context()
	// A killed worker's lease survives its process. Recover at the exact expiry.
	now := time.Unix(100, 0)
	if mode == "recover" {
		now = now.Add(time.Minute)
	}
	s := workerStoreWithOptions(t, dir, durable.Options{
		DeliveryLease: time.Minute,
		Now:           func() time.Time { return now },
	})
	pause := func() int {
		fmt.Print(barrier)
		select {}
	}
	if mode == "before-commit" {
		s.InstallOutboxBarrier(t, "Commit", pause)
	}
	snapshot, err := s.Load(ctx, "upload")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Version == 2 {
		if err := s.Apply(ctx, "upload", 2, machine.InputAck(42, 11)); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "after-commit" {
		pause()
	}
	dest, err := receiver.Open(filepath.Join(dir, "receiver.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dest.Close()
	for {
		ok, err := s.DeliverNext(ctx, "upload", func(ctx context.Context, d durable.Delivery) error {
			if err := receiver.Accept(ctx, dest, d); err != nil {
				return err
			}
			if mode == "after-effect" && d.Kind == "Commit" {
				pause()
			}
			if mode == "recover" {
				fmt.Printf("replayed %s/%d/%d %s\n", d.ID.UploadID, d.ID.Version, d.ID.Index, d.Kind)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			return
		}
	}
}

func command(t *testing.T, entry, dir, mode string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+entry+"$")
	cmd.Env = append(os.Environ(), "FSM_UPLOAD_TEST_DIR="+dir, "FSM_UPLOAD_TEST_MODE="+mode)
	cmd.Stderr = os.Stderr
	return cmd
}

func killAt(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, readErr := bufio.NewReader(out).ReadString('\n')
	killErr := cmd.Process.Kill()
	waitErr := cmd.Wait()
	if readErr != nil || line != barrier {
		t.Fatalf("waiting for crash point: %q, %v", line, readErr)
	}
	if killErr != nil || waitErr == nil {
		t.Fatalf("expected forced process exit: kill %v, wait %v", killErr, waitErr)
	}
}

func recoverUpload(t *testing.T, dir string) []string {
	t.Helper()
	out, err := command(t, "TestUploadWorker", dir, "recover").Output()
	if err != nil {
		t.Fatalf("recovery: %v\n%s", err, out)
	}
	var seen []string
	for line := range strings.SplitSeq(string(out), "\n") {
		if id, ok := strings.CutPrefix(line, "replayed "); ok {
			seen = append(seen, id)
		}
	}
	return seen
}

func receipts(t *testing.T, dir string) []string {
	t.Helper()
	db, err := receiver.Open(filepath.Join(dir, "receiver.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT upload_id || '/' || version || '/' || action_index || ' ' || kind FROM receipts ORDER BY rowid")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var seen []string
	for rows.Next() {
		var record string
		if err := rows.Scan(&record); err != nil {
			t.Fatal(err)
		}
		seen = append(seen, record)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return seen
}

func TestCrashRecovery(t *testing.T) {
	all := []string{"upload/1/0 SendPart", "upload/2/0 ArmTimer", "upload/3/0 CancelTimer", "upload/3/1 Commit"}
	for _, tc := range []struct {
		window         string
		version        int64
		before, replay []string
	}{
		{"before-commit", 2, nil, all},
		{"after-commit", 3, nil, all},
		{"after-effect", 3, all, all[3:]},
	} {
		t.Run(tc.window, func(t *testing.T) {
			dir := t.TempDir()
			s := workerStore(t, dir)
			ctx := t.Context()
			if err := s.Create(ctx, "upload"); err != nil {
				t.Fatal(err)
			}
			for i, input := range []machine.Input{machine.InputBegin(42), machine.InputSent(11)} {
				if err := s.Apply(ctx, "upload", int64(i), input); err != nil {
					t.Fatal(err)
				}
			}
			killAt(t, command(t, "TestUploadWorker", dir, tc.window))
			snap, err := s.Load(ctx, "upload")
			if err != nil || snap.Version != tc.version {
				t.Fatalf("version after kill = %d, %v; want %d", snap.Version, err, tc.version)
			}
			if got := receipts(t, dir); !slices.Equal(got, tc.before) {
				t.Fatalf("effects before restart = %v; want %v", got, tc.before)
			}
			if got := recoverUpload(t, dir); !slices.Equal(got, tc.replay) {
				t.Fatalf("first restart replayed %v; want %v", got, tc.replay)
			}
			if got := recoverUpload(t, dir); len(got) != 0 {
				t.Fatalf("second restart replayed %v", got)
			}
			if got := receipts(t, dir); !slices.Equal(got, all) {
				t.Fatalf("logical effects = %v; want %v", got, all)
			}
			final, err := s.Load(ctx, "upload")
			if err != nil || final.Version != 3 || !machine.InState(final.Session.State, machine.NodeDone()) {
				t.Fatalf("recovered snapshot = %+v, %v", final, err)
			}
		})
	}
}
