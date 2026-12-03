package durable

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func checkFire(t *testing.T, s *Store, want bool) {
	t.Helper()
	if got, err := s.FireDue(t.Context()); got != want || err != nil {
		t.Fatalf("FireDue = %v, %v; want %v", got, err, want)
	}
}

func TestDueBoundaryAndCompetingWorkers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upload.db")
	now := time.Unix(100, 987654321)
	first, second := openAt(t, path, &now), openAt(t, path, &now)
	waiting(t, first)
	now = now.Add(time.Minute - time.Nanosecond)
	checkFire(t, first, false)
	now = now.Add(time.Nanosecond)
	type result struct {
		consumed bool
		err      error
	}
	results := make(chan result, 2)
	for _, s := range []*Store{first, second} {
		go func() {
			ok, err := s.FireDue(t.Context())
			results <- result{ok, err}
		}()
	}
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.consumed == b.consumed {
		t.Fatalf("workers: %+v, %+v", a, b)
	}
	snap, err := first.Load(t.Context(), "upload")
	if err != nil || snap.Version != 3 || !machine.InState(snap.Session.State, machine.NodeSending()) {
		t.Fatalf("after timeout: %+v, %v", snap, err)
	}
	var kinds string
	if err := first.db.QueryRow("SELECT group_concat(kind, ',') FROM (SELECT kind FROM outbox WHERE version=3 ORDER BY action_index)").Scan(&kinds); err != nil || kinds != "CancelTimer,SendPart" {
		t.Fatalf("timeout effects = %q, %v", kinds, err)
	}
}

func TestFailedTimeoutRollsBackConsumption(t *testing.T) {
	now := time.Unix(100, 0)
	s := openAt(t, filepath.Join(t.TempDir(), "upload.db"), &now)
	waiting(t, s)
	now = now.Add(time.Minute)
	if _, err := s.db.Exec("CREATE TRIGGER fail_retry BEFORE INSERT ON outbox WHEN NEW.version=3 AND NEW.kind='SendPart' BEGIN SELECT RAISE(ABORT, 'failure'); END;"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.FireDue(t.Context()); ok || err == nil {
		t.Fatalf("failed FireDue = %v, %v", ok, err)
	}
	assertDeadline(t, s, "upload", math.MaxUint64, now)
	snap, err := s.Load(t.Context(), "upload")
	if err != nil || snap.Version != 2 || !machine.InState(snap.Session.State, machine.NodeAwaitingAck()) {
		t.Fatalf("after rollback: %+v, %v", snap, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER fail_retry"); err != nil {
		t.Fatal(err)
	}
	checkFire(t, s, true)
	checkFire(t, s, false)
}
