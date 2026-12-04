package durable

import (
	"errors"
	"math"
	"path/filepath"
	"testing"

	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func TestApplyOnceReceiptIsAtomic(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "upload.db"))
	waiting(t, s)
	ctx := t.Context()
	input := m.InputAck(42, math.MaxUint64)
	if _, err := s.ApplyOnce(ctx, "upload", "ack", 1, input); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale first submission: %v", err)
	}
	if _, err := s.db.Exec("CREATE TRIGGER fail_receipt BEFORE INSERT ON command_receipts BEGIN SELECT RAISE(ABORT, 'receipt failure'); END;"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.ApplyOnce(ctx, "upload", "ack", 2, input); v != 0 || err == nil {
		t.Fatalf("failed receipt = %d, %v", v, err)
	}
	var effects, deadlines int
	if err := s.db.QueryRow("SELECT (SELECT count(*) FROM outbox WHERE version=3), (SELECT count(*) FROM deadlines WHERE upload_id='upload')").Scan(&effects, &deadlines); err != nil || effects != 0 || deadlines != 1 {
		t.Fatalf("after rollback: effects=%d, deadlines=%d, err=%v", effects, deadlines, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER fail_receipt"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.ApplyOnce(ctx, "upload", "ack", 2, input); v != 3 || err != nil {
		t.Fatalf("retry after rollback = %d, %v", v, err)
	}
}

func TestApplyOnceKeysArePerUpload(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "uploads.db"))
	for _, id := range []string{"first", "second"} {
		if err := s.Create(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplyOnce(t.Context(), id, "", 0, m.InputPause()); err == nil {
			t.Fatal("accepted empty command ID")
		}
		if v, err := s.ApplyOnce(t.Context(), id, "start", 0, m.InputBegin(1)); v != 1 || err != nil {
			t.Fatalf("%s submission = %d, %v", id, v, err)
		}
		if snap, err := s.Load(t.Context(), id); err != nil || snap.Version != 1 {
			t.Fatalf("%s snapshot = %+v, %v", id, snap, err)
		}
	}
}

func TestCommandInputEncoding(t *testing.T) {
	for _, tc := range []struct {
		input m.Input
		want  string
	}{
		{m.InputBegin(0), "Begin 0"}, {m.InputSent(0), "Sent 0"}, {m.InputAck(math.MaxUint32, math.MaxUint64), "Ack 4294967295 18446744073709551615"},
		{m.InputTimeout(8), "Timeout 8"}, {m.InputPause(), "Pause"}, {m.InputResume(8), "Resume 8"}, {m.InputCancel(), "Cancel"},
	} {
		if got, err := commandInput(tc.input); err != nil || got != tc.want {
			t.Errorf("persisted input %q, %v; want %q", got, err, tc.want)
		}
	}
}
