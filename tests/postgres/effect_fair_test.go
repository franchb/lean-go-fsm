package postgres_test

import (
	"testing"
	"time"

	w "github.com/franchb/lean-go-fsm/workflow"
)

func TestEffectTurns(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		create := func(run string, n int) {
			t.Helper()
			batch := make([]w.Effect, n)
			for i := range batch {
				batch[i] = w.Effect{Kind: "deliver", Payload: []byte{byte(i)}}
			}
			if err := s.Create(ctx, run, []byte("initial"), batch...); err != nil {
				t.Fatal(err)
			}
		}
		claim := func(run string, index int, lease time.Duration) w.Claim {
			t.Helper()
			c, ok, err := s.ClaimNext(ctx, lease)
			if !ok || err != nil || c.Run != run || c.Version != 0 || c.Index != index || len(c.Payload) != 1 || int(c.Payload[0]) != index {
				t.Fatal("expected", run, index, "got", c, ok, err)
			}
			return c
		}
		ack := func(c w.Claim) {
			t.Helper()
			if ok, err := s.Ack(ctx, c); !ok || err != nil {
				t.Fatal(ok, err)
			}
		}
		const busy, peer, newcomer = "effects-a", "effects-z", "effects-0"
		create(busy, 5)
		create(peer, 2)
		old := claim(busy, 0, 50*time.Millisecond)
		time.Sleep(80 * time.Millisecond)
		// An expired lease must wait behind an already eligible peer.
		ack(claim(peer, 0, time.Minute))
		live := claim(busy, 0, time.Minute)
		if ok, err := s.Ack(ctx, old); err != nil || ok {
			t.Fatal("stale acknowledgement", ok, err)
		}
		ack(live)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		create(newcomer, 1)
		ack(claim(peer, 1, time.Minute))
		inflight := claim(busy, 1, time.Minute)
		ack(claim(newcomer, 0, time.Minute))
		if c, ok, err := s.ClaimNext(ctx, time.Minute); ok || err != nil {
			t.Fatal("passed older lease", c, ok, err)
		}
		ack(inflight)
		for i := 2; i < 5; i++ {
			ack(claim(busy, i, time.Minute))
		}
		if c, ok, err := s.ClaimNext(ctx, time.Minute); ok || err != nil {
			t.Fatal("duplicate", c, ok, err)
		}
	})
}

func TestConcurrentEffectTurns(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		e := w.Effect{Kind: "send", Payload: []byte("message")}
		for _, id := range []string{"race-effect-a", "race-effect-b"} {
			if err := s.Create(ctx, id, []byte("initial"), e, e); err != nil {
				t.Fatal(err)
			}
		}
		type result struct {
			c   w.Claim
			ok  bool
			err error
		}
		for index := range 2 {
			start := make(chan struct{})
			done := make(chan result, 2)
			for range 2 {
				go func() { <-start; c, ok, err := s.ClaimNext(ctx, time.Minute); done <- result{c, ok, err} }()
			}
			close(start)
			a, b := <-done, <-done
			if !a.ok || !b.ok || a.err != nil || b.err != nil || a.c.Run == b.c.Run || a.c.Index != index || b.c.Index != index {
				t.Fatal(a, b)
			}
			for _, c := range []w.Claim{a.c, b.c} {
				if ok, err := s.Ack(ctx, c); err != nil || !ok {
					t.Fatal(ok, err)
				}
			}
		}
	})
}
