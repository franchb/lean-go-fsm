package workflow

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestHistoryCheckpoint(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "upgrade.db")
	s, err := SQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	db, _, err := database(s)
	if err != nil {
		t.Fatal(err)
	}
	// A writer predating the journal has an existing nonzero version.
	if _, err := db.Exec("INSERT INTO fsm_runs(id,version,snapshot) VALUES('legacy',17,?)", []byte("known")); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = SQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Admit(ctx, "legacy", "next", "!"); err != nil {
		t.Fatal(err)
	}
	step := func(b []byte, in string) (Decision, error) {
		return Decision{Snapshot: append(b, in...), Accepted: true}, nil
	}
	if _, ok, err := s.ConsumeAny(ctx, step); !ok || err != nil {
		t.Fatal(ok, err)
	}
	h, err := ReadHistory(ctx, s, "legacy")
	if err != nil || h.BaseVersion != 17 || h.Version != 18 || len(h.Entries) != 1 {
		t.Fatal(h, err)
	}
	if raw, err := h.Replay(step); err != nil || string(raw) != "known!" {
		t.Fatal(raw, err)
	}
	h.Entries = nil
	if _, err := h.Replay(step); !errors.Is(err, ErrDiverged) {
		t.Fatal("missing entry", err)
	}
}

func TestReplayRejectsBrokenHistory(t *testing.T) {
	step := func(raw []byte, _ string) (Decision, error) { return Decision{Snapshot: raw}, nil }
	for _, corrupt := range []func(*History){
		func(h *History) { h.Entries[1].ID = "1" },
		func(h *History) { h.Entries[1].Sequence = 1 },
		func(h *History) { h.Entries[0].Version = 2 },
		func(h *History) { h.Snapshot = []byte("wrong") },
	} {
		h := History{Version: 2, Initial: []byte("ok"), Snapshot: []byte("ok")}
		for i, id := range []string{"1", "2"} {
			v := int64(i + 1)
			h.Entries = append(h.Entries, HistoryEntry{Version: v, ID: id, Sequence: v, Decision: Decision{Snapshot: []byte("ok")}})
		}
		corrupt(&h)
		if _, err := h.Replay(step); !errors.Is(err, ErrDiverged) {
			t.Fatal(err)
		}
	}
}
