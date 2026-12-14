package postgres_test

import (
	"errors"
	"slices"
	"testing"

	w "github.com/franchb/lean-go-fsm/workflow"
)

func raceTimers(t *testing.T, s w.Store, now int64) w.Receipt {
	t.Helper()
	type result struct {
		r   w.Receipt
		ok  bool
		err error
	}
	done := make(chan result, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			r, ok, err := w.FireDue(t.Context(), s, now)
			done <- result{r, ok, err}
		}()
	}
	close(start)
	a, b := <-done, <-done
	if a.err != nil || b.err != nil || a.ok == b.ok {
		t.Fatal("expected one admission", a, b)
	}
	if a.ok {
		return a.r
	}
	return b.r
}

func TestWorkflowTimers(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const run = "portable-timers"
		if err := s.Create(ctx, run, []byte("start")); err != nil {
			t.Fatal(err)
		}
		api := w.Contract[string, string]{Schema: "timer/v1"}
		expired := wire(t, api, "expired")
		api.Handle = func(_ []byte, cmd string) (w.Result[string], error) {
			d := w.Result[string]{Accepted: true, Snapshot: []byte(cmd), Reply: cmd}
			switch cmd {
			case "start":
				d.Timers = []w.TimerChange{{Name: "alarm", Due: 10, Input: "obsolete"}, {Name: "other", Due: 9, Input: "cancelled"}}
			case "replace":
				d.Timers = []w.TimerChange{{Name: "alarm", Due: 20, Input: expired}}
			case "cancel":
				d.Timers = []w.TimerChange{{Name: "other", Cancel: true}}
			case "expired":
			default:
				return d, errors.New("unexpected timer input")
			}
			return d, nil
		}
		admit := func(cmd string) {
			t.Helper()
			if _, err := s.Admit(ctx, run, cmd, wire(t, api, cmd)); err != nil {
				t.Fatal(err)
			}
		}
		consume := func(cmd string, v int64) {
			t.Helper()
			r, ok, err := s.ConsumeAny(ctx, api.Step)
			if err != nil || !ok || r.Version != v || !r.Accepted {
				t.Fatal(r, ok, err)
			}
			if got, err := api.Response(r); err != nil || got != cmd {
				t.Fatal(got, err)
			}
		}
		idle := func(now int64) {
			t.Helper()
			if r, ok, err := w.FireDue(ctx, s, now); ok || err != nil {
				t.Fatal("unexpected firing", r, ok, err)
			}
		}
		admit("start")
		consume("start", 1)
		idle(8)
		admit("replace")
		consume("replace", 2)
		admit("cancel")
		idle(9) // A queued command can cancel a due timer.
		consume("cancel", 3)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		want := []w.Timer{{Name: "alarm", Generation: 2, Due: 20, Input: expired}}
		if got, err := w.ListTimers(ctx, s, run); err != nil || !slices.Equal(got, want) {
			t.Fatal(got, err)
		}
		idle(19)
		r := raceTimers(t, s, 20)
		if r.Input != expired || r.ID != "@timer/2/alarm" || r.Sequence != 4 || r.Committed {
			t.Fatal(r)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		if got, err := s.Lookup(ctx, run, r.ID); err != nil || got != r {
			t.Fatal(got, err)
		}
		consume("expired", 4)
		idle(100)
		if got, err := w.ListTimers(ctx, s, run); err != nil || len(got) != 0 {
			t.Fatal(got, err)
		}
	})
}

func TestTimerRollback(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const run = "timer-rollback"
		if err := s.Create(ctx, run, []byte("old")); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Admit(ctx, run, "arm", "arm"); err != nil {
			t.Fatal(err)
		}
		_, ok, err := s.ConsumeAny(ctx, func([]byte, string) (w.Decision, error) {
			return w.Decision{Snapshot: []byte("new"), Timers: []w.TimerChange{
				{Name: "valid", Due: 5, Input: "early"},
				{Name: "invalid", Due: 6, Cancel: true},
			}}, nil
		})
		if ok || err == nil {
			t.Fatal("invalid batch committed")
		}
		if timers, err := w.ListTimers(ctx, s, run); err != nil || len(timers) != 0 {
			t.Fatal(timers, err)
		}
		if v, raw, err := s.Load(ctx, run); err != nil || v != 0 || string(raw) != "old" {
			t.Fatal(v, string(raw), err)
		}
		if r, ok, err := s.ConsumeAny(ctx, func(raw []byte, _ string) (w.Decision, error) {
			return w.Decision{Snapshot: raw, Accepted: true}, nil
		}); err != nil || !ok || r.Version != 1 {
			t.Fatal(r, ok, err)
		}
	})
}
