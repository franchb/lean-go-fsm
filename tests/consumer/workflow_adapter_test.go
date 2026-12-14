package consumer_test

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"testing"

	deployment "example.org/fsm-consumer/deployadapter"
	a "example.org/fsm-consumer/uploadadapter"
	deploy "github.com/franchb/lean-go-fsm/examples/deploy/machine"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
	w "github.com/franchb/lean-go-fsm/workflow"
)

func TestGeneratedWorkflow(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "session.db")
	open := func() w.Store {
		s, err := w.SQLite(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	s := open()
	api := a.Contract("part/v1")
	raw, start, err := a.Start(m.Data{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "u", raw, start...); err != nil {
		t.Fatal(err)
	}
	state, initial := m.StartEffects(m.Data{})
	if len(start) != len(initial) {
		t.Fatal(start, initial)
	}
	data := m.Data{}
	inputs := []m.Input{m.InputPause(), m.InputBegin(42), m.InputSent(7), m.InputPause(), m.InputResume(math.MaxUint64), m.InputAck(42, 7), m.InputAck(42, math.MaxUint64), m.InputTimeout(9), m.InputCancel()}
	for i, input := range inputs {
		id := fmt.Sprint(i)
		wire, err := api.Command(a.Command{Input: input})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Admit(ctx, "u", id, wire); err != nil {
			t.Fatal(err)
		}
		if i == 5 {
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s = open()
		}
		r, ok, err := s.ConsumeAny(ctx, api.Step)
		if !ok || err != nil {
			t.Fatal(r, err)
		}
		reply, err := api.Response(r)
		if err != nil {
			t.Fatal(err)
		}
		direct := m.ExplainInput(state, data, input)
		next, updated, effects := m.StepEffects(state, data, input)
		reason := ""
		if !direct.Accepted() {
			reason = direct.Reason.String()
		}
		if reply.Accepted != m.EnabledInput(state, data, input) || reply.Accepted != r.Accepted || reply.Reason != reason || r.Reason != reason || reply.State != next || reply.Data != updated {
			t.Fatal(i, reply, r)
		}
		decision, err := api.Step(raw, wire)
		if err != nil || len(decision.Effects) != len(effects) {
			t.Fatal(i, decision, err)
		}
		for j, e := range effects {
			var p a.EffectPayload
			got := decision.Effects[j]
			if err := json.Unmarshal(got.Payload, &p); err != nil || got.Kind != e.Kind.String() || p.Payload != e.Payload {
				t.Fatal(i, j, got, e, err)
			}
		}
		raw = decision.Snapshot
		state, data = next, updated
		if dup, err := s.Admit(ctx, "u", id, wire); err != nil || dup != r {
			t.Fatal(dup, err)
		}
	}
	h, err := w.ReadHistory(ctx, s, "u")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := h.Replay(api.Step); err != nil || !reflect.DeepEqual(got, raw) {
		t.Fatal(err)
	}
	if _, err := a.Restore([]byte("{}")); err == nil {
		t.Fatal("accepted truncated snapshot")
	}
	for _, bad := range []string{`["Ack",1]`, `["Ack",1,null]`, `["Begin",4294967296]`, `["Unknown"]`} {
		var c a.Command
		if json.Unmarshal([]byte(bad), &c) == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestGeneratedWorkflowDeploy(t *testing.T) {
	raw, start, err := deployment.Start(deploy.Data{})
	if err != nil || len(start) != 0 {
		t.Fatal(err, start)
	}
	api := deployment.Contract("deploy/v1")
	wire, err := api.Command(deployment.Command{Input: deploy.InputApprove(math.MaxUint64)})
	if err != nil {
		t.Fatal(err)
	}
	d, err := api.Step(raw, wire)
	if err != nil {
		t.Fatal(err)
	}
	got, err := deployment.Restore(d.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	want := deploy.ExplainInput(deploy.Initial(), deploy.Data{}, deploy.InputApprove(math.MaxUint64))
	if got.State != want.State || got.Data != want.Data || d.Accepted != want.Accepted() {
		t.Fatal(got, want)
	}
}
