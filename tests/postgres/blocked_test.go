package postgres_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	w "github.com/franchb/lean-go-fsm/workflow"
)

func TestBlockedCommands(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const a, b = "blocked-A", "blocked-B"
		current := w.Contract[string, string]{Schema: "order/v2", Handle: func(raw []byte, cmd string) (w.Result[string], error) {
			if cmd == "refuse" {
				return w.Result[string]{Snapshot: raw, Reason: "unavailable", Reply: "no"}, nil
			}
			return w.Result[string]{Snapshot: []byte(string(raw) + cmd), Accepted: true, Reply: cmd,
				Effects: []w.Effect{{Kind: cmd, Payload: raw}}}, nil
		}}
		old := current
		old.Schema = "order/v1"
		admit := func(run, id string, api w.Contract[string, string]) w.Receipt {
			t.Helper()
			wire, err := api.Command(id)
			if err != nil {
				t.Fatal(err)
			}
			r, err := s.Admit(ctx, run, id, wire)
			if err != nil {
				t.Fatal(err)
			}
			return r
		}
		if err := s.Create(ctx, a, []byte("start"), w.Effect{Kind: "initial", Payload: []byte("start")}); err != nil {
			t.Fatal(err)
		}
		if err := s.Create(ctx, b, []byte("start")); err != nil {
			t.Fatal(err)
		}
		first := admit(a, "pay", old)
		second := admit(a, "ship", current)
		admit(b, "refuse", current)

		if _, ok, err := s.ConsumeAny(ctx, current.StepOrBlock); ok || !errors.Is(err, w.ErrBlocked) {
			t.Fatal("incompatible command", ok, err)
		}
		r, ok, err := s.ConsumeAny(ctx, current.StepOrBlock)
		if err != nil || !ok || r.Run != b || !r.Committed || r.Accepted || r.Reason != "unavailable" {
			t.Fatal("ordinary refusal must commit on B", r, ok, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		want := []w.BlockedCommand{{Run: a, ID: "pay", Sequence: 1, Reason: "invalid-input"}}
		if got, err := s.ListBlocked(ctx); err != nil || !slices.Equal(got, want) {
			t.Fatal("lost block", got, err)
		}
		if ok, err := s.RetryBlocked(ctx, a, second.ID); ok || err != nil {
			t.Fatal("wrong command released head", ok, err)
		}
		if again := admit(a, first.ID, old); again != first {
			t.Fatal("retry changed admission", again)
		}
		if _, err := s.Admit(ctx, a, first.ID, second.Input); !errors.Is(err, w.ErrReuse) {
			t.Fatal("changed input", err)
		}
		if _, ok, err := s.ConsumeAny(ctx, current.StepOrBlock); ok || err != nil {
			t.Fatal("only blocked work should be idle", ok, err)
		}
		if v, raw, err := s.Load(ctx, a); err != nil || v != 0 || string(raw) != "start" {
			t.Fatal(v, string(raw), err)
		}
		if got, err := s.Lookup(ctx, a, second.ID); err != nil || got != second {
			t.Fatal("tail changed", got, err)
		}
		if got, err := w.Inspect(ctx, s); err != nil || got != (w.Backlog{Commands: 2, Effects: 1}) {
			t.Fatal("pending count", got, err)
		}
		claim := func(version int64, kind, payload string) {
			t.Helper()
			c, ok, err := s.ClaimNext(ctx, time.Minute)
			if err != nil || !ok || c.Run != a || c.Version != version || c.Index != 0 || c.Kind != kind || string(c.Payload) != payload {
				t.Fatal(c, ok, err)
			}
			if ack, err := s.Ack(ctx, c); err != nil || !ack {
				t.Fatal(ack, err)
			}
		}
		claim(0, "initial", "start")
		if ok, err := s.RetryBlocked(ctx, a, first.ID); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if ok, err := s.RetryBlocked(ctx, a, first.ID); ok || err != nil {
			t.Fatal("duplicate retry", ok, err)
		}
		if got, err := s.ListBlocked(ctx); err != nil || len(got) != 0 {
			t.Fatal(got, err)
		}
		// Deploy both decoders. No re-admission or change to either input.
		repaired := func(raw []byte, wire string) (w.Decision, error) {
			if wire == first.Input {
				return old.Step(raw, wire)
			}
			return current.Step(raw, wire)
		}
		for _, pending := range []w.Receipt{first, second} {
			r, ok, err := s.ConsumeAny(ctx, repaired)
			if err != nil || !ok || !r.Committed || !r.Accepted || r.Run != a || r.ID != pending.ID ||
				r.Input != pending.Input || r.Sequence != pending.Sequence || r.Version != pending.Sequence {
				t.Fatal("FIFO", r, ok, err)
			}
			if again, err := s.Admit(ctx, a, r.ID, r.Input); err != nil || again != r {
				t.Fatal("receipt changed", again, err)
			}
		}
		claim(1, "pay", "start")
		claim(2, "ship", "startpay")
		if got, err := w.Inspect(ctx, s); err != nil || got != (w.Backlog{}) {
			t.Fatal("duplicate work", got, err)
		}
	})
}

func TestExplicitBlock(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const run = "manual-block"
		if err := s.Create(ctx, run, []byte("initial")); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Admit(ctx, run, "cmd", "input"); err != nil {
			t.Fatal(err)
		}
		fail := func(err error) error {
			t.Helper()
			_, ok, got := s.ConsumeAny(ctx, func([]byte, string) (w.Decision, error) {
				return w.Decision{Snapshot: []byte("discard")}, err
			})
			if ok || got == nil {
				t.Fatal("failed step committed", ok, got)
			}
			return got
		}
		for _, e := range []error{errors.New("transient"), w.Block(" "), w.Block("bad\x00reason")} {
			if got := fail(e); !errors.Is(got, e) {
				t.Fatal(got)
			}
			if got, err := s.ListBlocked(ctx); err != nil || len(got) != 0 {
				t.Fatal("ordinary rollback should stay retryable", got, err)
			}
		}
		for range 2 {
			if got := fail(fmt.Errorf("secret detail: %w", w.Block("manual-review"))); !errors.Is(got, w.ErrBlocked) {
				t.Fatal(got)
			}
			if got, err := s.ListBlocked(ctx); err != nil || len(got) != 1 || got[0].Reason != "manual-review" {
				t.Fatal(got, err)
			}
			raceRetries(t, s, run, "cmd")
		}
		r, ok, err := s.ConsumeAny(ctx, func(raw []byte, input string) (w.Decision, error) {
			if string(raw) != "initial" || input != "input" {
				t.Fatal(string(raw), input)
			}
			return w.Decision{Snapshot: raw, Accepted: true}, nil
		})
		if err != nil || !ok || r.Version != 1 {
			t.Fatal(r, ok, err)
		}
	})
}

// Two operators act on the same blocked command. Exactly one releases it.
func raceRetries(t *testing.T, s w.Store, run, id string) {
	t.Helper()
	type result struct {
		ok  bool
		err error
	}
	start := make(chan struct{})
	done := make(chan result, 2)
	for range 2 {
		go func() {
			<-start
			ok, err := s.RetryBlocked(t.Context(), run, id)
			done <- result{ok, err}
		}()
	}
	close(start)
	a, b := <-done, <-done
	if a.err != nil || b.err != nil || a.ok == b.ok {
		t.Fatal("expected one release", a, b)
	}
}
