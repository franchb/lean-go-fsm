package postgres_test

import (
	"context"
	"errors"
	"testing"

	w "github.com/franchb/lean-go-fsm/workflow"
)

func TestBoundedRetries(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const run = "retry-a"
		for _, id := range []string{run, "retry-b"} {
			if err := s.Create(ctx, id, []byte("start")); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Admit(ctx, id, "1", id); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.Admit(ctx, run, "2", "tail"); err != nil {
			t.Fatal(err)
		}
		transient := errors.New("temporary")
		calls := 0
		broken := func(raw []byte, in string) (w.Decision, error) {
			if in != run {
				return w.Decision{Snapshot: raw, Accepted: true}, nil
			}
			calls++
			raw[0] = 'X'
			return w.Decision{Snapshot: raw, Effects: []w.Effect{{Kind: "discard", Payload: raw}}}, transient
		}
		wrap := func(step w.Step, n int64) w.Step {
			t.Helper()
			worker, err := w.WithRetryLimit(step, n)
			if err != nil {
				t.Fatal(err)
			}
			return worker
		}
		count := func(n, limit int64) {
			t.Helper()
			if got, max, err := w.RetryCount(ctx, s, run, "1"); err != nil || got != n || max != limit {
				t.Fatal(got, max, err)
			}
		}
		fail := func(limit int64, want error) {
			t.Helper()
			_, ok, err := s.ConsumeAny(ctx, wrap(broken, limit))
			if ok || !errors.Is(err, want) {
				t.Fatal(ok, err)
			}
			if want == w.ErrRetryScheduled && !errors.Is(err, transient) {
				t.Fatal("missing cause", err)
			}
		}
		fail(3, w.ErrRetryScheduled)
		count(1, 3)
		if r, ok, err := s.ConsumeAny(ctx, wrap(broken, 3)); !ok || err != nil || r.Run != "retry-b" {
			t.Fatal("other run stalled", r, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		fail(30, w.ErrRetryScheduled)
		count(2, 3)
		fail(30, w.ErrBlocked)
		count(3, 3)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		for range 5 {
			if _, ok, err := s.ConsumeAny(ctx, wrap(broken, 3)); ok || err != nil {
				t.Fatal(ok, err)
			}
		}
		if calls != 3 {
			t.Fatal("exceeded retry limit", calls)
		}
		if got, err := s.ListBlocked(ctx); err != nil || len(got) != 1 || got[0].Reason != "retry-exhausted" {
			t.Fatal(got, err)
		}
		if h, err := w.ReadHistory(ctx, s, run); err != nil || h.Version != 0 || string(h.Snapshot) != "start" || len(h.Entries) != 0 {
			t.Fatal(h, err)
		}
		if b, err := w.Inspect(ctx, s); err != nil || b.Commands != 2 || b.Effects != 0 {
			t.Fatal(b, err)
		}
		if ok, err := s.RetryBlocked(ctx, run, "2"); ok || err != nil {
			t.Fatal(ok, err)
		}
		count(3, 3)
		if ok, err := s.RetryBlocked(ctx, run, "1"); !ok || err != nil {
			t.Fatal(ok, err)
		}
		count(0, 0)
		aborted := wrap(func([]byte, string) (w.Decision, error) { return w.Decision{}, context.Canceled }, 1)
		if _, ok, err := s.ConsumeAny(ctx, aborted); ok || !errors.Is(err, context.Canceled) {
			t.Fatal(ok, err)
		}
		count(0, 0)
		fail(2, w.ErrRetryScheduled)
		fixed := wrap(func(raw []byte, _ string) (w.Decision, error) { return w.Decision{Snapshot: raw, Accepted: true}, nil }, 2)
		for _, id := range []string{"1", "2"} {
			if r, ok, err := s.ConsumeAny(ctx, fixed); err != nil || !ok || r.ID != id {
				t.Fatal(r, err)
			}
		}
		count(0, 0)
	})
}
