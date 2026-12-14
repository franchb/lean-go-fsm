package postgres_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	m "github.com/franchb/lean-go-fsm/examples/connection/machine"
	w "github.com/franchb/lean-go-fsm/workflow"
)

type signal struct{ Name string }
type response struct{ Allowed bool }

var signals = []m.Event{m.EventConnect(), m.EventReady(), m.EventClose(), m.EventAck(), m.EventRestartHandshake()}

func upgradeOpcode(op uint8) (signal, error) {
	if int(op) >= len(signals) {
		return signal{}, errors.New("unknown opcode")
	}
	return signal{signals[op].String()}, nil
}

var oldCommands = w.Contract[uint8, bool]{Schema: "connection/v1"}
var connectionCommands = w.Contract[signal, response]{
	Schema: "connection/v2",
	Handle: func(raw []byte, cmd signal) (w.Result[response], error) {
		var state m.State
		if err := json.Unmarshal(raw, &state); err != nil {
			return w.Result[response]{}, err
		}
		i := slices.IndexFunc(signals, func(e m.Event) bool { return e.String() == cmd.Name })
		if i < 0 {
			return w.Result[response]{}, errors.New("unknown signal")
		}
		e := signals[i]
		dest, actions := m.Step(state, e)
		next, err := json.Marshal(dest)
		allowed := m.Enabled(state, e)
		out := w.Result[response]{Snapshot: next, Accepted: allowed, Reply: response{allowed}}
		for _, action := range actions {
			out.Effects = append(out.Effects, w.Effect{Kind: action.String(), Payload: []byte(cmd.Name)})
		}
		return out, err
	},
}

func versioned(t *testing.T) w.Step {
	t.Helper()
	migration := w.Migrate(oldCommands, upgradeOpcode, func(r response) (bool, error) { return r.Allowed, nil })
	worker, err := w.VersionedStep(connectionCommands, migration)
	if err != nil {
		t.Fatal(err)
	}
	return worker
}

func wire[C, R any](t *testing.T, api w.Contract[C, R], c C) string {
	t.Helper()
	input, err := api.Command(c)
	if err != nil {
		t.Fatal(err)
	}
	return input
}

func TestCommandMigrationAgreement(t *testing.T) {
	worker := versioned(t)
	for _, state := range []m.State{m.StateIdle(), m.StateConnecting(), m.StateOpen(), m.StateClosing(), m.StateClosed(), m.StateHandshaking()} {
		raw, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		for op, event := range []m.Event{m.EventConnect(), m.EventReady(), m.EventClose(), m.EventAck(), m.EventRestartHandshake()} {
			input := wire(t, oldCommands, uint8(op))
			d, err := worker(raw, input)
			if err != nil {
				t.Fatal(err)
			}
			dest, actions := m.Step(state, event)
			want, err := json.Marshal(dest)
			if err != nil || !slices.Equal(d.Snapshot, want) || d.Accepted != m.Enabled(state, event) || len(d.Effects) != len(actions) {
				t.Fatal(state, op, d, err)
			}
			for i, a := range actions {
				if d.Effects[i].Kind != a.String() || string(d.Effects[i].Payload) != event.String() {
					t.Fatal(state, op, d.Effects)
				}
			}
			reply, err := oldCommands.Response(w.Receipt{Input: input, Committed: true, Reply: d.Reply})
			if err != nil || reply != d.Accepted {
				t.Fatal(reply, err)
			}
		}
	}
}

func TestMixedVersionRestart(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		const run = "mixed-versions"
		raw, err := json.Marshal(m.Initial())
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Create(ctx, run, raw); err != nil {
			t.Fatal(err)
		}
		inputs := []string{wire(t, oldCommands, 0), wire(t, connectionCommands, signal{m.EventReady().String()}), wire(t, oldCommands, 0)}
		for i, input := range inputs {
			if _, err := s.Admit(ctx, run, fmt.Sprint(i), input); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		if _, ok, err := s.ConsumeAny(ctx, connectionCommands.StepOrBlock); ok || !errors.Is(err, w.ErrBlocked) {
			t.Fatal(ok, err)
		}
		if ok, err := s.RetryBlocked(ctx, run, "0"); err != nil || !ok {
			t.Fatal(ok, err)
		}
		worker := versioned(t)
		var saved []w.Receipt
		for i, input := range inputs {
			r, ok, err := s.ConsumeAny(ctx, worker)
			if err != nil || !ok || r.Input != input || r.Version != int64(i+1) || r.Accepted != (i != 2) {
				t.Fatal(r, ok, err)
			}
			saved = append(saved, r)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		for _, r := range saved {
			got, err := s.Admit(ctx, run, r.ID, r.Input)
			if err != nil || got != r {
				t.Fatal(got, err)
			}
			if r.ID == "1" {
				if reply, err := connectionCommands.Response(got); err != nil || !reply.Allowed {
					t.Fatal(reply, err)
				}
			} else if reply, err := oldCommands.Response(got); err != nil || reply != r.Accepted {
				t.Fatal(reply, err)
			}
		}
		if _, err := s.Admit(ctx, run, "0", wire(t, connectionCommands, signal{m.EventConnect().String()})); !errors.Is(err, w.ErrReuse) {
			t.Fatal(err)
		}
		for {
			c, ok, err := s.ClaimNext(ctx, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				break
			}
			if ack, err := s.Ack(ctx, c); err != nil || !ack {
				t.Fatal(ack, err)
			}
		}
	})
}
