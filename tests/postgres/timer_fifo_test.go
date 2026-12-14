package postgres_test

import (
	"fmt"
	w "github.com/franchb/lean-go-fsm/workflow"
	"testing"
)

func TestTimerFIFO(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const run = "timer-fifo"
		if err := s.Create(ctx, run, []byte("start")); err != nil {
			t.Fatal(err)
		}
		add := func(id string) w.Receipt {
			t.Helper()
			r, err := s.Admit(ctx, run, id, id)
			if err != nil {
				t.Fatal(err)
			}
			return r
		}
		step := func(raw []byte, in string) (w.Decision, error) {
			d := w.Decision{Snapshot: raw, Accepted: true}
			switch in {
			case "arm", "arm2":
				d.Timers = []w.TimerChange{{Name: "tick", Due: 10, Input: "timeout"}}
			case "replace":
				d.Timers = []w.TimerChange{{Name: "tick", Due: 50, Input: "new"}}
			}
			return d, nil
		}
		next := func(want string) w.Receipt {
			t.Helper()
			r, ok, err := s.ConsumeAny(ctx, step)
			if err != nil || !ok || r.Input != want {
				t.Fatal("want", want, "got", r, err)
			}
			return r
		}
		add("arm")
		next("arm")
		add("older")
		done := make(chan error, 2)
		for range 2 {
			go func() {
				if _, ok, err := w.FireDue(ctx, s, 10); ok {
					done <- fmt.Errorf("passed older work")
				} else {
					done <- err
				}
			}()
		}
		for range 2 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		for i := 0; i < 100; i++ {
			r := add(fmt.Sprint(i))
			if r.Sequence != int64(i+4) {
				t.Fatal(r)
			}
			if _, ok, err := w.FireDue(ctx, s, 11); ok || err != nil {
				t.Fatal(ok, err)
			}
			switch i {
			case 0:
				next("older")
			case 1:
				if r := next("timeout"); r.ID != "@timer/1/tick" || r.Sequence != 3 {
					t.Fatal(r)
				}
			default:
				next(fmt.Sprint(i - 2))
			}
		}
		next("98")
		next("99")
		add("arm2")
		next("arm2")
		add("replace")
		if _, ok, err := w.FireDue(ctx, s, 11); ok || err != nil {
			t.Fatal(ok, err)
		}
		add("tail")
		next("replace")
		next("tail")
		if r, ok, err := w.FireDue(ctx, s, 50); !ok || err != nil || r.Input != "new" {
			t.Fatal(r, err)
		}
		next("new")
		if _, ok, err := s.ConsumeAny(ctx, step); ok || err != nil {
			t.Fatal("extra command", ok, err)
		}
	})
}
