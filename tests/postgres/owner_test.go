package postgres_test

import (
	w "github.com/franchb/lean-go-fsm/workflow"
	"testing"
)

func TestTimerOwners(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const run = "owned-timers"
		if err := s.Create(ctx, run, []byte("idle")); err != nil {
			t.Fatal(err)
		}
		api := w.Contract[string, string]{Schema: "link/v1"}
		api.Handle = func(raw []byte, cmd string) (w.Result[string], error) {
			out := w.Result[string]{Snapshot: []byte(cmd), Accepted: true, Reply: cmd}
			switch cmd {
			case "dial":
				out.TimerOwners = []string{"link/1", "dial/1"}
				out.Timers = []w.TimerChange{
					{Name: "connect", Due: 5, Owner: "dial/1", Input: "obsolete"},
					{Name: "watchdog", Due: 6, Owner: "dial/1", Input: "also-obsolete"},
					{Name: "parent", Due: 20, Owner: "link/1", Input: "parent-timeout"},
					{Name: "global", Due: 30, Input: "global-timeout"},
				}
			case "redial":
				out.TimerOwners = []string{"link/1", "dial/2"}
				out.Timers = []w.TimerChange{{Name: "connect", Due: 10, Owner: "dial/2", Input: "new"}}
			case "leave":
				out.TimerOwners = []string{}
			}
			return out, nil
		}
		add := func(cmd string) {
			t.Helper()
			if _, err := s.Admit(ctx, run, cmd, wire(t, api, cmd)); err != nil {
				t.Fatal(err)
			}
		}
		dispatch := func(cmd string) {
			t.Helper()
			r, ok, err := s.ConsumeAny(ctx, api.Step)
			if err != nil || !ok || r.ID != cmd {
				t.Fatal(r, ok, err)
			}
		}
		add("dial")
		dispatch("dial")
		add("redial")
		for range 2 {
			if _, ok, err := w.FireDue(ctx, s, 6); ok || err != nil {
				t.Fatal(ok, err)
			}
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		// Neither a missing list nor an inactive owner may silently change a timer.
		for _, bad := range []w.Decision{
			{Snapshot: []byte("missing")},
			{Snapshot: []byte("invalid"), TimerOwners: []string{"dial/2"}, Timers: []w.TimerChange{{Name: "bad", Owner: "dial/1"}}},
		} {
			if _, ok, err := s.ConsumeAny(ctx, func([]byte, string) (w.Decision, error) { return bad, nil }); ok || err == nil {
				t.Fatal("invalid owner accepted")
			}
			if got, err := w.ListTimers(ctx, s, run); err != nil || len(got) != 4 {
				t.Fatal(got, err)
			}
		}
		dispatch("redial")
		got, err := w.ListTimers(ctx, s, run)
		if err != nil || len(got) != 3 || got[0].Owner != "dial/2" || got[0].Generation != 2 || got[1].Owner != "link/1" || got[1].Generation != 1 {
			t.Fatal(got, err)
		}
		if _, ok, err := w.FireDue(ctx, s, 9); ok || err != nil {
			t.Fatal(ok, err)
		}
		add("leave")
		dispatch("leave")
		if _, ok, err := w.FireDue(ctx, s, 25); ok || err != nil {
			t.Fatal(ok, err)
		}
		if r, ok, err := w.FireDue(ctx, s, 30); !ok || err != nil || r.Input != "global-timeout" {
			t.Fatal(r, err)
		}
		if r, ok, err := s.ConsumeAny(ctx, func(raw []byte, in string) (w.Decision, error) { return w.Decision{Snapshot: raw, Accepted: true}, nil }); !ok || err != nil || r.ID != "@timer/1/global" {
			t.Fatal(r, err)
		}
		if _, ok, err := s.ConsumeAny(ctx, api.Step); ok || err != nil {
			t.Fatal("stale callback", err)
		}
	})
}
