package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	w "github.com/franchb/lean-go-fsm/workflow"
)

func TestArchiveRun(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const run = "archive"
		terminal := func(raw []byte) bool { return string(raw) == "done" }
		if _, err := w.IsArchived(ctx, s, run); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
		if err := s.Create(ctx, run, []byte("open")); err != nil {
			t.Fatal(err)
		}
		if ok, err := w.ArchiveRun(ctx, s, run, terminal); ok || !errors.Is(err, w.ErrNotTerminal) {
			t.Fatal(ok, err)
		}
		step := func(raw []byte, in string) (w.Decision, error) {
			if in == "close" {
				return w.Decision{Snapshot: []byte("done"), Accepted: true, Reply: "closed",
					Effects: []w.Effect{{Kind: "notify", Payload: []byte("closed")}},
					Timers:  []w.TimerChange{{Name: "settle", Due: 10, Input: "settle"}}}, nil
			}
			return w.Decision{Snapshot: raw, Reason: "complete", Reply: "ignored"}, nil
		}
		if _, err := s.Admit(ctx, run, "once", "close"); err != nil {
			t.Fatal(err)
		}
		first, ok, err := s.ConsumeAny(ctx, step)
		if !ok || err != nil || !first.Accepted {
			t.Fatal(first, err)
		}
		pending := func() {
			t.Helper()
			if ok, err := w.ArchiveRun(ctx, s, run, terminal); ok || !errors.Is(err, w.ErrOutstanding) {
				t.Fatal(ok, err)
			}
		}
		c, ok, err := s.ClaimNext(ctx, time.Minute)
		if err != nil || !ok {
			t.Fatal(err)
		}
		pending()
		if ok, err := s.Ack(ctx, c); err != nil || !ok {
			t.Fatal(ok, err)
		}
		pending() // live timer
		if _, ok, err := w.FireDue(ctx, s, 10); !ok || err != nil {
			t.Fatal(ok, err)
		}
		pending() // pending timeout
		if _, ok, err := s.ConsumeAny(ctx, func([]byte, string) (w.Decision, error) { return w.Decision{}, w.Block("manual") }); ok || !errors.Is(err, w.ErrBlocked) {
			t.Fatal(err)
		}
		pending() // blocked command
		if ok, err := s.RetryBlocked(ctx, run, "@timer/1/settle"); !ok || err != nil {
			t.Fatal(ok, err)
		}
		last, ok, err := s.ConsumeAny(ctx, step)
		if err != nil || !ok || last.Accepted {
			t.Fatal(last, err)
		}
		if ok, err := w.ArchiveRun(ctx, s, run, terminal); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		if ok, err := w.IsArchived(ctx, s, run); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if ok, err := w.ArchiveRun(ctx, s, run, terminal); ok || err != nil {
			t.Fatal(ok, err)
		}
		for _, r := range []w.Receipt{first, last} {
			if got, err := s.Admit(ctx, run, r.ID, r.Input); err != nil || got != r {
				t.Fatal(got, err)
			}
		}
		if _, err := s.Admit(ctx, run, first.ID, "changed"); !errors.Is(err, w.ErrReuse) {
			t.Fatal(err)
		}
		if _, err := s.Admit(ctx, run, "new", "start"); !errors.Is(err, w.ErrArchived) {
			t.Fatal(err)
		}
		if err := s.Create(ctx, run, []byte("new")); err == nil {
			t.Fatal("reused run")
		}
		if err := w.UpgradeRun(ctx, s, run, 2, []byte("done"), w.UpgradePlan{}); !errors.Is(err, w.ErrArchived) {
			t.Fatal(err)
		}
		h, err := w.ReadHistory(ctx, s, run)
		if err != nil || h.Version != 2 || len(h.Entries) != 2 {
			t.Fatal(h, err)
		}
		if raw, err := h.Replay(step); err != nil || !terminal(raw) {
			t.Fatal(string(raw), err)
		}
	})
}

func TestArchiveRace(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		s := reopen()
		const run = "archive-race"
		if err := s.Create(ctx, run, []byte("ended"), w.Effect{Kind: "final", Payload: []byte("ok")}); err != nil {
			t.Fatal(err)
		}
		c, ok, err := s.ClaimNext(ctx, time.Minute)
		if !ok || err != nil {
			t.Fatal(ok, err)
		}
		if ok, err := w.ArchiveRun(ctx, s, run, func([]byte) bool { return true }); ok || !errors.Is(err, w.ErrOutstanding) {
			t.Fatal("active lease", ok, err)
		}
		if ok, err := s.Ack(ctx, c); !ok || err != nil {
			t.Fatal(ok, err)
		}
		entered, release := make(chan struct{}), make(chan struct{})
		sealed, admitted := make(chan error, 1), make(chan error, 1)
		go func() {
			ok, err := w.ArchiveRun(ctx, s, run, func(raw []byte) bool {
				close(entered)
				select {
				case <-release:
					return string(raw) == "ended"
				case <-ctx.Done():
					return false
				}
			})
			if !ok && err == nil {
				err = errors.New("failed to seal")
			}
			sealed <- err
		}()
		select {
		case <-entered:
		case err := <-sealed:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		go func() { _, err := s.Admit(ctx, run, "late", "pay"); admitted <- err }()
		close(release)
		if err := <-sealed; err != nil {
			t.Fatal(err)
		}
		if err := <-admitted; !errors.Is(err, w.ErrArchived) {
			t.Fatal(err)
		}
		if _, err := s.Lookup(ctx, run, "late"); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
	})
}
