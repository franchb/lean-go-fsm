package consumer_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/upload/durable"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

func TestCommandReceiptUploadReasons(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "upload.db")
	open := func() *durable.Store {
		s, err := durable.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	s := open()
	if err := s.Create(ctx, "u"); err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		id     string
		input  m.Input
		reason string
	}{
		{"begin", m.InputBegin(42), ""}, {"sent0", m.InputSent(0), "nonfresh-sent"},
		{"sent", m.InputSent(7), ""}, {"pause", m.InputPause(), ""},
		{"old", m.InputResume(7), "nonfresh-resume"}, {"resume", m.InputResume(8), ""},
		{"late", m.InputTimeout(7), "wrong-timeout"}, {"ack7", m.InputAck(42, 7), "stale-ack"},
		{"ack9", m.InputAck(42, 9), "future-ack"}, {"part", m.InputAck(41, 7), "wrong-part"},
		{"pause2", m.InputPause(), ""}, {"resume2", m.InputResume(9), ""},
		{"accepted", m.InputAck(42, 9), ""}, {"again", m.InputAck(42, 9), "unavailable"},
	}
	for n, x := range steps {
		v, err := s.ApplyOnce(ctx, "u", x.id, int64(n), x.input)
		if err != nil || v != int64(n+1) {
			t.Fatal(x.id, v, err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = open()
	for n, x := range steps {
		v, err := s.ApplyOnce(ctx, "u", x.id, 0, x.input)
		if err != nil || v != int64(n+1) {
			t.Fatal(x.id, v, err)
		}
		r, ok, err := s.LookupCommand(ctx, "u", x.id)
		want := sqliteoutbox.OutcomeAccepted
		if x.reason != "" {
			want = sqliteoutbox.OutcomeRefused
		}
		if err != nil || !ok || r.Version != v || r.Outcome != want || r.Reason != x.reason {
			t.Fatal(x.id, r, err)
		}
	}
	if _, err := s.ApplyOnce(ctx, "u", "ack9", 0, m.InputAck(42, 10)); !errors.Is(err, sqliteoutbox.ErrCommandReuse) {
		t.Fatal(err)
	}
	if snap, err := s.Load(ctx, "u"); err != nil || snap.Version != int64(len(steps)) {
		t.Fatal(snap, err)
	}
}

func TestCommandReceiptQueuedReason(t *testing.T) {
	ctx := t.Context()
	q, err := sqliteoutbox.Open(filepath.Join(t.TempDir(), "reason.db"), "instances", func(string, []byte) (string, error) { return "", nil }, sqliteoutbox.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	if _, err := q.DB().Exec("CREATE TABLE instances(id TEXT PRIMARY KEY); INSERT INTO instances VALUES('a')"); err != nil {
		t.Fatal(err)
	}
	pending, err := q.Admit(ctx, "a", "cmd", "x")
	if err != nil {
		t.Fatal(err)
	}
	decide := func(_ *sql.Tx, _ sqliteoutbox.Admission) (sqliteoutbox.CommandDecision, error) {
		return sqliteoutbox.CommandDecision{Version: 1, Accepted: true, Reason: "denied"}, nil
	}
	if _, _, err := q.ConsumeAny(ctx, decide); err == nil {
		t.Fatal("accepted a refusal code on success")
	}
	if r, ok, err := q.LookupCommand(ctx, "a", "cmd"); err != nil || !ok || r != pending {
		t.Fatal(r, err)
	}
	r, ok, err := q.ConsumeAny(ctx, func(_ *sql.Tx, _ sqliteoutbox.Admission) (sqliteoutbox.CommandDecision, error) {
		return sqliteoutbox.CommandDecision{Version: 1, Reason: "denied"}, nil
	})
	if err != nil || !ok || r.Reason != "denied" || r.Outcome != sqliteoutbox.OutcomeRefused {
		t.Fatal(r, err)
	}
	if got, err := q.Admit(ctx, "a", "cmd", "x"); err != nil || got != r {
		t.Fatal(got, err)
	}
}
