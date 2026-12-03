package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/franchb/lean-go-fsm/examples/upload"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func openAt(t *testing.T, path string, now *time.Time) *Store {
	t.Helper()
	s, err := OpenWithOptions(path, Options{AckTimeout: time.Minute, Now: func() time.Time { return *now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func assertDeadline(t *testing.T, s *Store, id string, attempt uint64, want time.Time) {
	t.Helper()
	var token string
	var sec, nsec int64
	err := s.db.QueryRow("SELECT attempt, due_sec, due_nsec FROM deadlines WHERE upload_id=?", id).Scan(&token, &sec, &nsec)
	if want.IsZero() && errors.Is(err, sql.ErrNoRows) {
		return
	}
	if err != nil || token != strconv.FormatUint(attempt, 10) || !time.Unix(sec, nsec).Equal(want) {
		t.Fatalf("deadline for %s = %s %v (%v), want %d %v", id, token, time.Unix(sec, nsec), err, attempt, want)
	}
}

func TestDeadlineSurvivesReopenAndRelay(t *testing.T) {
	now := time.Unix(100, 123)
	path := filepath.Join(t.TempDir(), "upload.db")
	s := openAt(t, path, &now)
	waiting(t, s)
	due := now.Add(time.Minute)
	assertDeadline(t, s, "upload", math.MaxUint64, due)
	now = now.Add(11 * time.Minute)
	other := openAt(t, path, &now)
	for {
		ok, err := other.DeliverNext(t.Context(), "upload", func(context.Context, Delivery) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
	}
	assertDeadline(t, other, "upload", math.MaxUint64, due)
	if err := other.Apply(t.Context(), "upload", 2, machine.InputAck(42, math.MaxUint64)); err != nil {
		t.Fatal(err)
	}
	assertDeadline(t, s, "upload", 0, time.Time{})
}

func TestUpgradeArmsOnlyActiveLegacyWaiters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	active, _ := upload.Start()
	active, _ = active.Apply(machine.InputBegin(42))
	active, _ = active.Apply(machine.InputSent(11))
	paused, _ := active.Apply(machine.InputPause())
	for id, session := range map[string]upload.Session{"waiting": active, "paused": paused} {
		data, err := json.Marshal(session)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO uploads VALUES (?,7,?)", id, data); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Unix(120, 7654321)
	due := now
	s := openAt(t, path, &now)
	assertDeadline(t, s, "waiting", 11, due)
	assertDeadline(t, s, "paused", 0, time.Time{})
	snap, err := s.Load(t.Context(), "waiting")
	if err != nil || snap.Version != 7 || snap.Session != active {
		t.Fatalf("upgrade changed snapshot: %+v, %v", snap, err)
	}
	now = now.Add(time.Hour)
	assertDeadline(t, openAt(t, path, &now), "waiting", 11, due)
}
