package parcel_test

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"

	m "example.org/flat-membership/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

// The same caller compiles and runs against both generated packages.
// These are its only handlers. Observe each method relative to the commit.
type parcel struct {
	state             m.State
	calls             []fsmtest.ExecutionStep
	staged, committed []string
}

func (p *parcel) call(phase fsmtest.ExecutionPhase, method string) error {
	name := "GoParcel.Action." + method
	p.calls = append(p.calls, fsmtest.ExecutionStep{Phase: phase, Action: name})
	if phase == fsmtest.Transactional {
		p.staged = append(p.staged, name)
	}
	return nil
}

func (p *parcel) Record(context.Context) error {
	return p.call(fsmtest.Transactional, "Record")
}

func (p *parcel) Notify(context.Context) error {
	return p.call(fsmtest.AfterCommitCall, "Notify")
}

func (p *parcel) run(_ context.Context, evaluate func(m.State, m.LocalHandlers) (m.Decision, error)) (m.CommitStatus, error) {
	d, err := evaluate(p.state, p)
	if err != nil || !d.Handled {
		p.calls = append(p.calls, fsmtest.ExecutionStep{Phase: fsmtest.RolledBack})
		return m.RolledBack, err
	}
	p.state, p.committed = d.State, p.staged
	p.calls = append(p.calls, fsmtest.ExecutionStep{Phase: fsmtest.Committed})
	return m.Committed, nil
}

func expected(_, _, action string) fsmtest.ExecutionStep {
	switch action {
	case "GoParcel.Action.Record":
		return fsmtest.ExecutionStep{Action: action, Phase: fsmtest.Transactional}
	case "GoParcel.Action.Notify":
		return fsmtest.ExecutionStep{Action: action, Phase: fsmtest.AfterCommitCall}
	}
	return fsmtest.ExecutionStep{}
}

func (p *parcel) send(ctx context.Context, e m.Event) (bool, fsmtest.Execution, error) {
	p.calls, p.staged, p.committed = nil, nil, nil
	enabled := m.Enabled(p.state, e)
	listed := slices.Contains(m.EnabledEvents(p.state), e)
	next, actions := m.Step(p.state, e)
	out, err := m.Execute(ctx, e, p.run, p)
	if err != nil {
		return false, fsmtest.Execution{}, err
	}
	var methods []string
	for _, call := range p.calls {
		if call.Action != "" {
			methods = append(methods, call.Action)
		}
	}
	if enabled != listed || enabled != out.Handled || (out.Commit == m.Committed) != enabled ||
		next != p.state || next != out.State || !slices.Equal(out.Actions, actions) ||
		!slices.EqualFunc(actions, methods, func(action m.Action, name string) bool { return action.String() == name }) {
		return false, fsmtest.Execution{}, fmt.Errorf("Enabled %t, Step %s %v, Execute %+v, calls %v", enabled, next, actions, out, p.calls)
	}
	return out.Handled, fsmtest.Execution{Attempts: [][]fsmtest.ExecutionStep{p.calls}, Committed: p.committed}, nil
}

func TestParcel(t *testing.T) {
	if state, actions := m.Start(); state != m.Initial() || len(actions) != 0 {
		t.Fatalf("unexpected startup %s %v", state, actions)
	}
	events := map[string]m.Event{
		"GoParcel.Event.Submit":  m.EventSubmit(),
		"GoParcel.Event.Deliver": m.EventDeliver(),
		"GoParcel.Event.Cancel":  m.EventCancel(),
	}
	for i, name := range []string{"singles.json", "pairs.json"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		spec, err := fsmtest.Parse(data, "GoParcel", "GoParcel.State.Draft",
			"GoParcel.Event.Submit", "GoParcel.Event.Deliver", "GoParcel.Event.Cancel")
		if err != nil || spec.TestedCommands() != i+1 {
			t.Fatalf("invalid %s: %v", name, err)
		}
		err = fsmtest.ReplayExecutions(spec, expected, func() fsmtest.ExecutionAdapter {
			p := &parcel{state: m.Initial()}
			return fsmtest.ExecutionAdapter{
				State: func() (string, error) { return p.state.String(), nil },
				Send:  func(_, event string) (bool, fsmtest.Execution, error) { return p.send(t.Context(), events[event]) },
			}
		})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
