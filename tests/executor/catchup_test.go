package executor_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	m "example.org/executor/machine"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestCatchUpJournal(t *testing.T) {
	raw, err := os.ReadFile("declaration.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, ctx := string(raw), t.Context()
	dsn := filepath.Join(t.TempDir(), "monitor.db") + "?_busy_timeout=10000"
	db, store := journalDB(t, dsn)
	if _, err := db.Exec("CREATE TABLE journal_writes(action TEXT)"); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, "sub", m.Initial().String()); err != nil {
		t.Fatal(err)
	}
	var receipts []m.CommandReceipt
	for _, q := range []m.CommandRequest{
		journalCommand("first", m.EventBulk()),
		journalCommand("second", m.EventRetry()),
		journalCommand("third", m.EventAck()),
	} {
		result, err := runJournal(ctx, store, q)
		if err != nil || result.Replay || result.Receipt == nil {
			t.Fatal(result, err)
		}
		receipts = append(receipts, m.CommandReceipt(*result.Receipt))
	}
	lookup := store.CommitLookup(ctx)
	start := func() *gotable.CommitStream {
		t.Helper()
		pair, err := gotable.StartMonitorPair(doc, "active", nil)
		if err != nil {
			t.Fatal(err)
		}
		stream, err := pair.StrictCommits("sub", lookup)
		if err != nil {
			t.Fatal(err)
		}
		return stream
	}
	save := func(s *gotable.CommitStream) []byte {
		t.Helper()
		raw, err := s.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	s, clean := start(), start()
	third := receipts[2]
	if err := third.ReportCommit(m.Committed, s); !errors.Is(err, gotable.ErrRevisionGap) || s.Position() != 0 {
		t.Fatal(err)
	}
	for i := range 2 {
		pos, err := s.CatchUp(2, 1)
		if err != nil || pos != uint64(i+1) {
			t.Fatal(pos, err)
		}
		raw := save(s)
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		db, store = journalDB(t, dsn)
		lookup = store.CommitLookup(ctx)
		if _, err := gotable.RestoreCommitStream(doc, "other", raw, pos, lookup); !errors.Is(err, gotable.ErrCheckpoint) {
			t.Fatal("foreign checkpoint", err)
		}
		s, err = gotable.RestoreCommitStream(doc, "sub", raw, pos, lookup)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := third.ReportCommit(m.Committed, s); err != nil {
		t.Fatal(err)
	}
	for _, r := range receipts {
		if err := r.ReportCommit(m.Committed, clean); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(save(clean), save(s)) || s.Position() != 3 {
		t.Fatal(s.Memory(), clean.Memory())
	}
	if err := third.ReportCommit(m.Committed, s); err != nil {
		t.Fatal(err)
	}
	third.Operation = "changed"
	if err := third.ReportCommit(m.Committed, s); !errors.Is(err, gotable.ErrRevisionConflict) {
		t.Fatal(err)
	}
	if pos, err := s.CatchUp(4, 1); !errors.Is(err, gotable.ErrUnverifiable) || pos != 3 || !bytes.Equal(save(clean), save(s)) {
		t.Fatal(pos, err)
	}
}
