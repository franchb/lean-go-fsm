package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	w "github.com/franchb/lean-go-fsm/workflow"
)

func TestDispatchAt(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		const run = "conditional"
		s := reopen()
		if err := s.Create(ctx, run, []byte("open")); err != nil {
			t.Fatal(err)
		}
		rev, _, err := w.LoadRevision(ctx, s, run)
		if err != nil {
			t.Fatal(err)
		}
		var calls atomic.Int32
		step := func(raw []byte, in string) (w.Decision, error) {
			calls.Add(1)
			return w.Decision{Snapshot: []byte(in), Accepted: true, Reply: in, Effects: []w.Effect{{Kind: "notify", Payload: []byte(in)}}}, nil
		}
		type result struct {
			r   w.Receipt
			err error
			id  string
		}
		done := make(chan result, 2)
		start := make(chan struct{})
		for _, id := range []string{"left", "right"} {
			go func() { <-start; r, err := w.DispatchAt(ctx, s, run, id, id, rev, step); done <- result{r, err, id} }()
		}
		close(start)
		win, loss := <-done, <-done
		if win.err != nil {
			win, loss = loss, win
		}
		if win.err != nil || !win.r.Committed || win.r.Version != 1 || win.r.Reply != win.id || !errors.Is(loss.err, w.ErrStaleRevision) || calls.Load() != 1 {
			t.Fatal(win, loss, calls.Load())
		}
		if _, err := s.Lookup(ctx, run, loss.id); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("stale admission", err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		if r, err := w.DispatchAt(ctx, s, run, win.id, win.id, rev, step); err != nil || r != win.r || calls.Load() != 1 {
			t.Fatal("lost receipt", r, err)
		}
		if _, err := w.DispatchAt(ctx, s, run, win.id, "changed", rev, step); !errors.Is(err, w.ErrReuse) {
			t.Fatal(err)
		}
		c, ok, err := s.ClaimNext(ctx, time.Minute)
		if err != nil || !ok || string(c.Payload) != win.id {
			t.Fatal(c, err)
		}
		if ok, err := s.Ack(ctx, c); err != nil || !ok {
			t.Fatal(ok, err)
		}
		next, _, err := w.LoadRevision(ctx, s, run)
		if err != nil {
			t.Fatal(err)
		}
		if queued, err := s.Admit(ctx, run, "queued", "again"); err != nil {
			t.Fatal(err)
		} else if got, err := w.DispatchAt(ctx, s, run, "queued", "again", next, step); err != nil || got != queued {
			t.Fatal(got, err)
		}
		if _, err := w.DispatchAt(ctx, s, run, "new", "new", next, step); !errors.Is(err, w.ErrBusy) {
			t.Fatal("passed queue", err)
		}
		if r, ok, err := s.ConsumeAny(ctx, historyStep); !ok || err != nil || r.Version != 2 || r.Accepted {
			t.Fatal(r, err)
		}
		if _, err := w.DispatchAt(ctx, s, run, "new", "new", next, step); !errors.Is(err, w.ErrStaleRevision) {
			t.Fatal("missed refusal version", err)
		}
		if calls.Load() != 1 {
			t.Fatal("unexpected dispatch", calls.Load())
		}
		latest, _, err := w.LoadRevision(ctx, s, run)
		if err != nil {
			t.Fatal(err)
		}
		failure := errors.New("try later")
		if _, err := w.DispatchAt(ctx, s, run, "new", "again", latest, func([]byte, string) (w.Decision, error) { return w.Decision{}, failure }); !errors.Is(err, failure) {
			t.Fatal(err)
		}
		r, err := w.DispatchAt(ctx, s, run, "new", "again", latest, historyStep)
		if err != nil || !r.Committed || r.Accepted || r.Version != 3 || r.Sequence != 3 || r.Reason != "already-paid" {
			t.Fatal(r, err)
		}
		if b, err := w.Inspect(ctx, s); err != nil || b != (w.Backlog{}) {
			t.Fatal(b, err)
		}
		if err := w.CompactHistory(ctx, s, run, 2, func(raw []byte, in string) (w.Decision, error) {
			if in == win.id {
				return step(raw, in)
			}
			return historyStep(raw, in)
		}); err != nil {
			t.Fatal(err)
		}
		if got, err := w.DispatchAt(ctx, s, run, win.id, win.id, rev, step); err != nil || got != win.r {
			t.Fatal(got, err)
		}
	})
}

func TestDispatchAfterUpgrade(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const run = "upgraded-revision"
		if err := s.Create(ctx, run, []byte("old")); err != nil {
			t.Fatal(err)
		}
		rev, raw, err := w.LoadRevision(ctx, s, run)
		if err != nil {
			t.Fatal(err)
		}
		plan := w.UpgradePlan{Name: "rename", Convert: func([]byte) ([]byte, error) { return []byte("new"), nil },
			Check: func(from, to []byte) error {
				if string(from) != "old" || string(to) != "new" {
					return errors.New("wrong snapshot")
				}
				return nil
			}}
		if err := w.UpgradeRun(ctx, s, run, rev.Version, raw, plan); err != nil {
			t.Fatal(err)
		}
		if _, err := w.DispatchAt(ctx, s, run, "1", "again", rev, historyStep); !errors.Is(err, w.ErrStaleRevision) {
			t.Fatal("missed snapshot migration", err)
		}
		fresh, _, err := w.LoadRevision(ctx, s, run)
		if err != nil || fresh.Version != rev.Version || fresh.Digest == rev.Digest {
			t.Fatal(fresh, err)
		}
		if r, err := w.DispatchAt(ctx, s, run, "1", "again", fresh, historyStep); err != nil || r.Sequence != 1 || r.Version != 1 {
			t.Fatal(r, err)
		}
	})
}
