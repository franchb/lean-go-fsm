package postgres_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	m "github.com/franchb/lean-go-fsm/examples/connection/machine"
	w "github.com/franchb/lean-go-fsm/workflow"
	"path/filepath"
	"testing"
	"time"
)

func stores(t *testing.T, test func(*testing.T, func() w.Store)) {
	for _, name := range []string{"sqlite", "postgres"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "app.db")
			test(t, func() w.Store {
				var s w.Store
				var err error
				if name == "sqlite" {
					s, err = w.SQLite(t.Context(), path)
				} else {
					s, err = w.Postgres(t.Context(), open(t))
				}
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { s.Close() })
				return s
			})
		})
	}
}

func TestPortable(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		raw, err := json.Marshal(m.Initial())
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Create(ctx, "portable", raw); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Lookup(ctx, "portable", "1"); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
		events := []m.Event{m.EventReady(), m.EventConnect(), m.EventReady()}
		for i, e := range events {
			r, err := s.Admit(ctx, "portable", fmt.Sprint(i), e.String())
			if err != nil || r.Sequence != int64(i+1) || r.Committed {
				t.Fatal(r, err)
			}
		}
		if _, err := s.Admit(ctx, "portable", "0", "changed"); !errors.Is(err, w.ErrReuse) {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		for i, e := range events {
			if i == 1 {
				broken := func(b []byte, in string) (w.Decision, error) {
					d, err := step(b, in)
					d.Effects = append(d.Effects, w.Effect{Kind: "bad"})
					return d, err
				}
				if _, ok, err := s.ConsumeAny(ctx, broken); ok || err == nil {
					t.Fatal("missing rollback", err)
				}
				if v, b, err := s.Load(ctx, "portable"); v != 1 || string(b) != string(raw) || err != nil {
					t.Fatal(v, b, err)
				}
				if _, ok, err := s.ClaimNext(ctx, time.Minute); ok || err != nil {
					t.Fatal(ok, err)
				}
				if r, err := s.Lookup(ctx, "portable", "1"); err != nil || r.Committed {
					t.Fatal(r, err)
				}
			}
			d, err := step(raw, e.String())
			if err != nil {
				t.Fatal(err)
			}
			r, ok, err := s.ConsumeAny(ctx, step)
			if !ok || err != nil || r.ID != fmt.Sprint(i) || r.Version != int64(i+1) || !r.Committed || r.Accepted != d.Accepted || r.Reason != d.Reason {
				t.Fatal(r, err)
			}
			if again, err := s.Admit(ctx, "portable", r.ID, e.String()); err != nil || again != r {
				t.Fatal(again, err)
			}
			raw = d.Snapshot
			if v, b, err := s.Load(ctx, "portable"); err != nil || v != r.Version || string(b) != string(raw) {
				t.Fatal(v, b, err)
			}
		}
		if _, ok, err := s.ConsumeAny(ctx, step); ok || err != nil {
			t.Fatal(ok, err)
		}
		old, ok, err := s.ClaimNext(ctx, 50*time.Millisecond)
		if err != nil || !ok || old.Version != 2 {
			t.Fatal(old, err)
		}
		time.Sleep(75 * time.Millisecond)
		if ok, err := s.Ack(ctx, old); err != nil || ok {
			t.Fatal(ok, err)
		}
		for _, v := range []int64{2, 3} {
			c, ok, err := s.ClaimNext(ctx, time.Minute)
			if !ok || err != nil || c.Version != v || c.Index != 0 {
				t.Fatal(c, err)
			}
			if ok, err := s.Ack(ctx, old); err != nil || ok {
				t.Fatal("stale ack", err)
			}
			if _, ok, err := s.ClaimNext(ctx, time.Minute); err != nil || ok {
				t.Fatal("overtook head", err)
			}
			if ok, err := s.Ack(ctx, c); err != nil || !ok {
				t.Fatal(ok, err)
			}
		}
	})
}

func TestPortableWorkers(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		s := reopen()
		if err := s.Create(ctx, "contended", []byte("0")); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Admit(ctx, "contended", "1", "next"); err != nil {
			t.Fatal(err)
		}
		entered, done := make(chan struct{}), make(chan error, 1)
		release := make(chan struct{})
		go func() {
			_, ok, err := s.ConsumeAny(ctx, func([]byte, string) (w.Decision, error) {
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
					return w.Decision{}, ctx.Err()
				}
				return w.Decision{Snapshot: []byte("1"), Accepted: true}, nil
			})
			if !ok && err == nil {
				err = errors.New("lost work")
			}
			done <- err
		}()
		select {
		case <-entered:
		case err := <-done:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		_, ok, err := s.ConsumeAny(ctx, step)
		close(release)
		if e := <-done; e != nil || ok || !errors.Is(err, w.ErrBusy) {
			t.Fatal(ok, err, e)
		}
		if _, ok, err := s.ConsumeAny(ctx, step); ok || err != nil {
			t.Fatal(ok, err)
		}
	})
}
