package postgres_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	m "github.com/franchb/lean-go-fsm/examples/connection/machine"
	w "github.com/franchb/lean-go-fsm/workflow"
)

func TestCompactHistory(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const run = "compact"
		raw, err := json.Marshal(m.Initial())
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Create(ctx, run, raw); err != nil {
			t.Fatal(err)
		}
		dispatch := func(id string, event m.Event) w.Receipt {
			t.Helper()
			if _, err := s.Admit(ctx, run, id, event.String()); err != nil {
				t.Fatal(err)
			}
			r, ok, err := s.ConsumeAny(ctx, upgradeStep)
			if !ok || err != nil || r.ID != id {
				t.Fatal(r, err)
			}
			return r
		}
		refused := dispatch("early", m.EventReady())
		accepted := dispatch("dial", m.EventConnect())
		if refused.Accepted || !accepted.Accepted {
			t.Fatal(refused, accepted)
		}
		v, b, err := s.Load(ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		plan := checkedUpgrade()
		if err := w.UpgradeRun(ctx, s, run, v, b, plan); err != nil {
			t.Fatal(err)
		}
		dispatch("ready", m.EventReady())
		before, err := w.ReadHistory(ctx, s, run)
		if err != nil {
			t.Fatal(err)
		}
		drift := func(raw []byte, input string) (w.Decision, error) {
			d, e := upgradeStep(raw, input)
			if bytes.Equal(d.Snapshot, before.Snapshot) {
				d.Reply = "unexpected"
			}
			return d, e
		}
		if err := w.CompactHistory(ctx, s, run, 2, drift, plan); !errors.Is(err, w.ErrDiverged) {
			t.Fatal("unchecked suffix", err)
		}
		if err := w.CompactHistory(ctx, s, run, 2, upgradeStep); !errors.Is(err, w.ErrDiverged) {
			t.Fatal("missing plan", err)
		}
		if got, err := w.ReadHistory(ctx, s, run); err != nil || !reflect.DeepEqual(got, before) {
			t.Fatal("destructive failure", err)
		}
		if err := w.CompactHistory(ctx, s, run, 1, upgradeStep, plan); err != nil {
			t.Fatal(err)
		}
		h, err := w.ReadHistory(ctx, s, run)
		if err != nil || h.BaseVersion != 1 || len(h.Entries) != 2 || len(h.Upgrades) != 1 {
			t.Fatal(h, err)
		}
		if err := w.CompactHistory(ctx, s, run, 2, upgradeStep, plan); err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		h, err = w.ReadHistory(ctx, s, run)
		if err != nil || h.BaseVersion != 2 || h.BaseOrdinal != 1 || len(h.Entries) != 1 || len(h.Upgrades) != 0 {
			t.Fatal(h, err)
		}
		if got, err := h.Replay(upgradeStep); err != nil || !bytes.Equal(got, before.Snapshot) {
			t.Fatal(got, err)
		}
		if err := w.UpgradeRun(ctx, s, run, h.Version, h.Snapshot, plan); !errors.Is(err, w.ErrStaleUpgrade) {
			t.Fatal("reused upgrade", err)
		}
		for _, prior := range []w.Receipt{refused, accepted} {
			if again, err := s.Admit(ctx, run, prior.ID, prior.Input); err != nil || prior != again {
				t.Fatal(again, err)
			}
		}
		if _, err := s.Admit(ctx, run, "dial", "other"); !errors.Is(err, w.ErrReuse) {
			t.Fatal("lost conflict", err)
		}
		if timer, ok, err := w.FireDue(ctx, s, 5); !ok || err != nil || timer.ID != "@timer/2/timeout" {
			t.Fatal(timer, err)
		}
		if _, ok, err := s.ConsumeAny(ctx, upgradeStep); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if err := w.CompactHistory(ctx, s, run, 4, upgradeStep); err != nil {
			t.Fatal(err)
		}
		h, err = w.ReadHistory(ctx, s, run)
		if err != nil || h.BaseVersion != 4 || len(h.Entries) != 0 {
			t.Fatal(h, err)
		}
		for {
			c, ok, err := s.ClaimNext(ctx, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				break
			}
			if ok, err := s.Ack(ctx, c); err != nil || !ok {
				t.Fatal(ok, err)
			}
		}
	})
}

func TestCompactConcurrentDispatch(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		s := reopen()
		const run = "compact-race"
		if err := s.Create(ctx, run, []byte("start")); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"one", "two"} {
			if _, err := s.Admit(ctx, run, id, "again"); err != nil {
				t.Fatal(err)
			}
		}
		if _, ok, err := s.ConsumeAny(ctx, historyStep); err != nil || !ok {
			t.Fatal(ok, err)
		}
		entered, release := make(chan struct{}), make(chan struct{})
		done := make(chan error, 1)
		go func() {
			done <- w.CompactHistory(ctx, s, run, 1, func(b []byte, in string) (w.Decision, error) {
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
					return w.Decision{}, ctx.Err()
				}
				return historyStep(b, in)
			})
		}()
		select {
		case <-entered:
		case err := <-done:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		_, ok, err := s.ConsumeAny(ctx, historyStep)
		close(release)
		if conflict := <-done; !ok || err != nil || !errors.Is(conflict, w.ErrHistoryChanged) {
			t.Fatal(ok, err, conflict)
		}
		if h, err := w.ReadHistory(ctx, s, run); err != nil || h.BaseVersion != 0 || len(h.Entries) != 2 {
			t.Fatal(h, err)
		}
	})
}
