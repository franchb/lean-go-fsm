package postgres_test

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
	"time"

	w "github.com/franchb/lean-go-fsm/workflow"
)

func historyStep(raw []byte, input string) (w.Decision, error) {
	switch input {
	case "pay":
		return w.Decision{Snapshot: append(raw, 'P'), Accepted: true, Reply: "paid",
			Effects: []w.Effect{{Kind: "send", Payload: []byte{0, 1, 255}}},
			Timers:  []w.TimerChange{{Name: "deadline", Due: 10, Input: "expire"}}}, nil
	case "again":
		return w.Decision{Snapshot: raw, Reason: "already-paid", Reply: "no"}, nil
	case "expire":
		return w.Decision{Snapshot: append(raw, 'X'), Accepted: true}, nil
	default:
		return w.Decision{}, errors.New("unexpected input")
	}
}

func TestWorkflowHistory(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const run = "replay"
		if err := s.Create(ctx, run, []byte{}); err != nil {
			t.Fatal(err)
		}
		initial, err := w.ReadHistory(ctx, s, run)
		if err != nil || initial.BaseVersion != 0 || len(initial.Entries) != 0 {
			t.Fatal(initial, err)
		}
		for _, id := range []string{"pay", "again"} {
			if _, err := s.Admit(ctx, run, id, id); err != nil {
				t.Fatal(err)
			}
		}
		// A failed transaction must not create a log entry.
		_, ok, err := s.ConsumeAny(ctx, func(raw []byte, input string) (w.Decision, error) {
			d, err := historyStep(raw, input)
			d.Effects[0].Payload = nil
			return d, err
		})
		if ok || err == nil {
			t.Fatal("expected rollback")
		}
		if h, err := w.ReadHistory(ctx, s, run); err != nil || len(h.Entries) != 0 {
			t.Fatal(h, err)
		}
		for _, id := range []string{"pay", "again"} {
			r, ok, err := s.ConsumeAny(ctx, historyStep)
			if err != nil || !ok || r.ID != id {
				t.Fatal(r, ok, err)
			}
			if dup, err := s.Admit(ctx, run, id, id); err != nil || dup != r {
				t.Fatal(dup, err)
			}
		}
		c, ok, err := s.ClaimNext(ctx, time.Minute)
		if err != nil || !ok {
			t.Fatal(c, err)
		}
		if ok, err := s.Ack(ctx, c); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if _, ok, err := w.FireDue(ctx, s, 10); err != nil || !ok {
			t.Fatal(ok, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		h, err := w.ReadHistory(ctx, s, run)
		if err != nil || h.Version != 2 || len(h.Entries) != 2 || h.Entries[1].Decision.Reason != "already-paid" {
			t.Fatal(h, err)
		}
		if raw, err := h.Replay(historyStep); err != nil || string(raw) != "P" {
			t.Fatal(raw, err)
		}
		if r, ok, err := s.ConsumeAny(ctx, historyStep); err != nil || !ok || r.Input != "expire" {
			t.Fatal(r, ok, err)
		}
		final, err := w.ReadHistory(ctx, s, run)
		if err != nil || len(final.Entries) != 3 || final.Entries[2].ID != "@timer/1/deadline" {
			t.Fatal(final, err)
		}
		if raw, err := final.Replay(historyStep); err != nil || !bytes.Equal(raw, []byte("PX")) {
			t.Fatal(raw, err)
		}
		for field, change := range map[string]func(*w.Decision){
			"snapshot": func(d *w.Decision) { d.Snapshot = []byte("bad") },
			"effect":   func(d *w.Decision) { d.Effects[0].Payload[1]++ },
			"timer":    func(d *w.Decision) { d.Timers[0].Due++ },
			"reply":    func(d *w.Decision) { d.Reply = "changed" },
			"accepted": func(d *w.Decision) { d.Accepted = false },
			"reason":   func(d *w.Decision) { d.Reason = "changed" },
		} {
			_, err := final.Replay(func(raw []byte, in string) (w.Decision, error) {
				d, e := historyStep(raw, in)
				if in == "pay" {
					change(&d)
				}
				return d, e
			})
			if !errors.Is(err, w.ErrDiverged) {
				t.Fatal("missed", field, err)
			}
		}
		if back, err := w.Inspect(ctx, s); err != nil || back != (w.Backlog{}) {
			t.Fatal(back, err)
		}
		if alarms, err := w.ListTimers(ctx, s, run); err != nil || len(alarms) != 0 {
			t.Fatal(alarms, err)
		}
		if after, err := w.ReadHistory(ctx, s, run); err != nil || !reflect.DeepEqual(after, final) {
			t.Fatal("replay wrote history", err)
		}
	})
}
