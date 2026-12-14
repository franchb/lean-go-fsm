package postgres_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	m "github.com/franchb/lean-go-fsm/examples/connection/machine"
	w "github.com/franchb/lean-go-fsm/workflow"
)

type envelopeV2 struct {
	Schema  int
	Control m.State
	Closed  bool
}

func convertControl(raw []byte) ([]byte, error) {
	var control m.State
	if err := json.Unmarshal(raw, &control); err != nil {
		return nil, err
	}
	return json.Marshal(envelopeV2{2, control, control == m.StateClosed()})
}

func checkedUpgrade() w.UpgradePlan {
	return w.UpgradePlan{Name: "connection/v2", Convert: convertControl,
		Check: func(before, after []byte) error {
			var old m.State
			var fresh envelopeV2
			if err := json.Unmarshal(before, &old); err != nil {
				return err
			}
			if err := json.Unmarshal(after, &fresh); err != nil {
				return err
			}
			if fresh.Schema != 2 || fresh.Control != old || fresh.Closed != (old == m.StateClosed()) {
				return errors.New("lost connection state")
			}
			return nil
		},
		CheckInput: func(input string) error {
			for _, event := range signals {
				if input == event.String() {
					return nil
				}
			}
			return errors.New("unknown input")
		},
		CheckEffect: func(e w.Effect) error {
			if e.Kind != m.ActionDial().String() || string(e.Payload) != m.EventConnect().String() {
				return errors.New("unknown effect")
			}
			return nil
		},
	}
}

// Dispatch the same control machine on both sides of the envelope change.
func upgradeStep(raw []byte, input string) (w.Decision, error) {
	var env envelopeV2
	if err := json.Unmarshal(raw, &env); err != nil {
		return w.Decision{}, err
	}
	if env.Schema == 2 {
		var err error
		raw, err = json.Marshal(env.Control)
		if err != nil {
			return w.Decision{}, err
		}
	}
	d, err := step(raw, input)
	if err != nil {
		return d, err
	}
	if input == m.EventConnect().String() {
		d.Timers = []w.TimerChange{{Name: "timeout", Due: 5, Input: m.EventRestartHandshake().String()}}
	}
	if env.Schema == 2 {
		d.Snapshot, err = convertControl(d.Snapshot)
	}
	return d, err
}

func TestUpgradeRun(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const run = "upgrade"
		initial, err := json.Marshal(m.Initial())
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Create(ctx, run, initial); err != nil {
			t.Fatal(err)
		}
		for _, e := range []m.Event{m.EventConnect(), m.EventReady()} {
			if _, err := s.Admit(ctx, run, e.String(), e.String()); err != nil {
				t.Fatal(err)
			}
		}
		r, ok, err := s.ConsumeAny(ctx, upgradeStep)
		if !ok || err != nil || !r.Accepted {
			t.Fatal(r, err)
		}
		lease, ok, err := s.ClaimNext(ctx, time.Minute)
		if !ok || err != nil {
			t.Fatal(lease, err)
		}
		before, err := w.ReadHistory(ctx, s, run)
		if err != nil {
			t.Fatal(err)
		}
		v, raw := before.Version, before.Snapshot
		plan := checkedUpgrade()
		if err := w.UpgradeRun(ctx, s, run, v-1, raw, plan); !errors.Is(err, w.ErrStaleUpgrade) {
			t.Fatal(err)
		}
		for _, reject := range []func(*w.UpgradePlan){
			func(p *w.UpgradePlan) { p.Check = nil },
			func(p *w.UpgradePlan) { p.Convert = func([]byte) ([]byte, error) { return convertControl(initial) } },
			func(p *w.UpgradePlan) { p.CheckInput = nil },
			func(p *w.UpgradePlan) {
				p.CheckInput = func(input string) error {
					if input == m.EventRestartHandshake().String() {
						return errors.New("unsupported live timer")
					}
					return nil
				}
			},
			func(p *w.UpgradePlan) { p.CheckEffect = nil },
		} {
			bad := plan
			reject(&bad)
			if err := w.UpgradeRun(ctx, s, run, v, raw, bad); !errors.Is(err, w.ErrIncompatible) {
				t.Fatal(err)
			}
			if h, err := w.ReadHistory(ctx, s, run); err != nil || !reflect.DeepEqual(h, before) {
				t.Fatal("failed upgrade altered history", err)
			}
		}
		results := make(chan error, 2)
		for range 2 {
			go func() { results <- w.UpgradeRun(ctx, s, run, v, raw, plan) }()
		}
		first, second := <-results, <-results
		if first != nil {
			first, second = second, first
		}
		if first != nil || !errors.Is(second, w.ErrStaleUpgrade) {
			t.Fatal("expected one successful upgrade", first, second)
		}
		want, err := convertControl(raw)
		if err != nil {
			t.Fatal(err)
		}
		if version, got, err := s.Load(ctx, run); err != nil || version != v || !bytes.Equal(got, want) {
			t.Fatal(version, string(got), err)
		}
		if ok, err := s.Ack(ctx, lease); !ok || err != nil {
			t.Fatal("existing lease lost", err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		if got, err := s.Admit(ctx, run, r.ID, r.Input); err != nil || got != r {
			t.Fatal("receipt changed", got, err)
		}
		if next, ok, err := s.ConsumeAny(ctx, upgradeStep); !ok || err != nil || next.Version != 2 || !next.Accepted {
			t.Fatal(next, err)
		}
		if timer, ok, err := w.FireDue(ctx, s, 5); !ok || err != nil || timer.ID != "@timer/1/timeout" {
			t.Fatal(timer, err)
		}
		if next, ok, err := s.ConsumeAny(ctx, upgradeStep); !ok || err != nil || next.Version != 3 || !next.Accepted {
			t.Fatal(next, err)
		}
		h, err := w.ReadHistory(ctx, s, run)
		if err != nil || len(h.Upgrades) != 1 || h.Upgrades[0].Version != 1 || len(h.Entries) != 3 {
			t.Fatal(h, err)
		}
		if _, err := h.Replay(upgradeStep); !errors.Is(err, w.ErrDiverged) {
			t.Fatal("unverified migration", err)
		}
		if got, err := h.Replay(upgradeStep, plan); err != nil || !bytes.Equal(got, h.Snapshot) {
			t.Fatal(string(got), err)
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
