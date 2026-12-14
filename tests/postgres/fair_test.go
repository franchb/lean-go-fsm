package postgres_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strconv"
	"testing"

	w "github.com/franchb/lean-go-fsm/workflow"
)

func TestFairTurns(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const hot, cold, blocked, late = "fair-a", "fair-z", "fair-hold", "fair-0"
		admit := func(run string, seq int) {
			t.Helper()
			id := strconv.Itoa(seq)
			if _, err := s.Admit(ctx, run, id, run); err != nil {
				t.Fatal(err)
			}
		}
		for _, id := range []string{hot, blocked, cold, late} {
			if err := s.Create(ctx, id, []byte("start")); err != nil {
				t.Fatal(err)
			}
		}
		for i := 1; i <= 5; i++ {
			admit(hot, i)
		}
		admit(blocked, 1)
		admit(cold, 1)
		admit(cold, 2)
		step := func(raw []byte, in string) (w.Decision, error) {
			return w.Decision{Snapshot: raw, Accepted: in != cold}, nil
		}
		next := func(id string, seq int64) {
			t.Helper()
			r, ok, err := s.ConsumeAny(ctx, step)
			if err != nil || !ok || r.Run != id || r.Sequence != seq || r.Version != seq || r.Accepted != (id != cold) {
				t.Fatal("want", id, seq, "got", r, ok, err)
			}
		}
		next(hot, 1)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		admit(hot, 6)
		admit(cold, 1)
		admit(late, 1)
		_, ok, err := s.ConsumeAny(ctx, func(_ []byte, in string) (w.Decision, error) {
			if in != blocked {
				t.Fatalf("lost turn on restart, got %s", in)
			}
			return w.Decision{}, w.Block("repair")
		})
		if ok || !errors.Is(err, w.ErrBlocked) {
			t.Fatal(ok, err)
		}
		temporary := errors.New("retry")
		_, ok, err = s.ConsumeAny(ctx, func(_ []byte, in string) (w.Decision, error) {
			if in != cold {
				t.Fatalf("cold run starved by %s", in)
			}
			return w.Decision{}, temporary
		})
		if ok || !errors.Is(err, temporary) {
			t.Fatal(ok, err)
		}
		next(cold, 1)
		next(hot, 2)
		next(late, 1)
		next(cold, 2)
		if ok, err := s.RetryBlocked(ctx, blocked, "1"); err != nil || !ok {
			t.Fatal(ok, err)
		}
		next(blocked, 1)
		for i := int64(3); i <= 6; i++ {
			next(hot, i)
		}
		if _, ok, err := s.ConsumeAny(ctx, step); ok || err != nil {
			t.Fatal(ok, err)
		}
	})
}

func TestBackfillTurns(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "upgrade.db")
			s := checkoutDB(t, driver, path)
			const run = "before-turns"
			if err := s.Create(ctx, run, []byte("original")); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Admit(ctx, run, "first", "old"); err != nil {
				t.Fatal(err)
			}
			// Simulate an earlier writer by removing just this test run's ticket.
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			var db *sql.DB
			if driver == "postgres" {
				db = open(t)
			} else {
				var err error
				db, err = sql.Open("sqlite3", path)
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.ExecContext(ctx, "DELETE FROM fsm_turns WHERE run=$1", run); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			s = checkoutDB(t, driver, path)
			r, ok, err := s.ConsumeAny(ctx, func(raw []byte, in string) (w.Decision, error) {
				return w.Decision{Snapshot: raw, Accepted: true}, nil
			})
			if err != nil || !ok || r.Run != run || r.ID != "first" || r.Version != 1 {
				t.Fatal(r, ok, err)
			}
		})
	}
}
