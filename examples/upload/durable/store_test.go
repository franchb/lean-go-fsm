package durable

import (
	"errors"
	"math"
	"path/filepath"
	"sync"
	"testing"

	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func openStore(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func waiting(t *testing.T, s *Store) {
	t.Helper()
	ctx := t.Context()
	if err := s.Create(ctx, "upload"); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, "upload", 0, machine.InputBegin(42)); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, "upload", 1, machine.InputSent(math.MaxUint64)); err != nil {
		t.Fatal(err)
	}
}

func TestAtomicTransition(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "upload #1.db")
	s := openStore(t, path)
	waiting(t, s)
	before, err := s.Load(ctx, "upload")
	if err != nil {
		t.Fatal(err)
	}
	ack := machine.InputAck(42, math.MaxUint64)
	// Fail on the second action, after the snapshot update and first insert.
	if _, err := s.db.Exec("CREATE TRIGGER inject BEFORE INSERT ON outbox WHEN NEW.kind='Commit' BEGIN SELECT RAISE(ABORT, 'injected'); END;"); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, "upload", 2, ack); err == nil {
		t.Fatal("expected injected failure")
	}
	reopened := openStore(t, path)
	after, err := reopened.Load(ctx, "upload")
	if err != nil || before != after {
		t.Fatalf("rolled-back snapshot = %+v, %v; want %+v", after, err, before)
	}
	var count int
	if err := reopened.db.QueryRow("SELECT count(*) FROM outbox WHERE version=3").Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial outbox count = %d, %v", count, err)
	}
	if _, err := reopened.db.Exec("DROP TRIGGER inject"); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Apply(ctx, "upload", 2, ack); err != nil {
		t.Fatal(err)
	}
	final, err := s.Load(ctx, "upload")
	if err != nil || final.Version != 3 || !machine.InState(final.Session.State, machine.NodeDone()) {
		t.Fatalf("committed snapshot = %+v, %v", final, err)
	}
}

func TestConcurrentWritersUseExpectedVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upload.db")
	a, b := openStore(t, path), openStore(t, path)
	if err := a.Create(t.Context(), "upload"); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, store := range []*Store{a, b} {
		wg.Go(func() { errs <- store.Apply(t.Context(), "upload", 0, machine.InputBegin(42)) })
	}
	wg.Wait()
	x, y := <-errs, <-errs
	if !(x == nil && errors.Is(y, ErrConflict) || y == nil && errors.Is(x, ErrConflict)) {
		t.Fatalf("competing writes returned %v and %v", x, y)
	}
}
