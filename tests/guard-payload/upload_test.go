package upload_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	m "example.org/guard-payload/machine"
	"example.org/guard-payload/upload"
)

type handlers struct {
	writes, reviews []upload.Arguments
	keys            []m.DeliveryKey
}

func (h *handlers) Record(_ context.Context, args upload.Arguments) error {
	h.writes = append(h.writes, args)
	return nil
}

func (h *handlers) Review(_ context.Context, args upload.Arguments) error {
	h.reviews = append(h.reviews, args)
	return nil
}

func (h *handlers) bind(key m.DeliveryKey) upload.ExternalHandlers {
	h.keys = append(h.keys, key)
	return h
}

type snapshot struct {
	State m.State
	Plan  upload.EffectPlan
}

func TestGuardedArguments(t *testing.T) {
	ctx := t.Context()
	h := new(handlers)
	s := m.Initial()
	d, p, err := upload.Stage(ctx, "upload", "stale", s, upload.Ack{Part: 1, Attempt: 2}, h)
	if err != nil || d.Handled || d.State != s || len(d.Actions) != 0 || len(p.Arguments) != 0 || p.Validate() == nil {
		t.Fatal("explicit refusal leaked work", d, p, err)
	}
	// No child predicate matches part 2. The parent selects the same
	// method twice. Capture both numbers before any subsequent dispatch.
	request := upload.CommandRequest{Workflow: "upload", Operation: "review", Input: upload.Ack{Part: 2, Attempt: 1}}
	q, err := upload.StageCommand(ctx, request, m.CommandEvidence{CanStage: true}, s, 1, h)
	want := upload.Arguments{Requested: 2, Active: 1}
	if err != nil || q.Receipt == nil || q.Plan == nil || len(h.writes) != 0 || len(h.reviews) != 0 ||
		!slices.Equal(q.Plan.Arguments, []upload.Arguments{want, want}) {
		t.Fatal(q, h, err)
	}
	// An exact child match updates part 1 to 2. Record sees the two
	// configurations in one transaction. Neither changes the prior plan.
	d, p, err = upload.Stage(ctx, "upload", "advance", s, upload.Ack{Part: 1, Attempt: 1}, h)
	if err != nil || !d.Handled || d.State == s || len(p.Arguments) != 0 ||
		!slices.Equal(h.writes, []upload.Arguments{{Active: 1, Next: 2}}) {
		t.Fatal(d, p, h, err)
	}
	data, err := json.Marshal(snapshot{State: d.State, Plan: *q.Plan})
	if err != nil {
		t.Fatal(err)
	}
	var restored snapshot
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	leaf, fields, err := upload.Inspect(restored.State)
	if err != nil || leaf != "sending" || fields.Part != 2 {
		t.Fatal(leaf, fields, err)
	}
	h = new(handlers)
	for _, i := range []int{0, 0, 1} {
		next, err := restored.Plan.DeliverNext(ctx, h.bind)
		if err != nil || next.Plan.Next != i+1 {
			t.Fatal(i, next, err)
		}
		if len(h.keys) > 1 { // Lose the first cursor write, then recover.
			restored.Plan = next
		}
	}
	first := m.DeliveryKey{Workflow: "upload", Operation: "review", Ordinal: 0}
	second := m.DeliveryKey{Workflow: "upload", Operation: "review", Ordinal: 1}
	if !slices.Equal(h.keys, []m.DeliveryKey{first, first, second}) ||
		!slices.Equal(h.reviews, []upload.Arguments{want, want, want}) {
		t.Fatal(h)
	}
}

func TestGuardedPlanValidation(t *testing.T) {
	ctx := t.Context()
	h := new(handlers)
	_, p, err := upload.Stage(ctx, "upload", "review", m.Initial(), upload.Ack{Part: 2, Attempt: 1}, h)
	if err != nil || p.Validate() != nil {
		t.Fatal(p, err)
	}
	for _, mutate := range []func(*upload.EffectPlan){
		func(p *upload.EffectPlan) {
			a := &p.Arguments[0]
			a.Active, a.Requested = a.Requested, a.Active
		},
		func(p *upload.EffectPlan) { p.Arguments[1].Next++ },
		func(p *upload.EffectPlan) { p.Arguments = p.Arguments[:1] },
		func(p *upload.EffectPlan) { p.Event = m.EventAckV1V2().String() },
		func(p *upload.EffectPlan) { p.Source = m.StateSendingV2V1().String() },
	} {
		bad := p
		bad.Arguments = slices.Clone(p.Arguments)
		mutate(&bad)
		if _, err := bad.DeliverNext(ctx, h.bind); err == nil || len(h.keys)+len(h.reviews) != 0 {
			t.Fatalf("delivered corrupt plan %+v: %v", bad, err)
		}
	}
	_, _, err = upload.Stage(ctx, "upload", "invalid", m.Initial(), upload.Ack{Part: 3, Attempt: 1}, h)
	if !errors.Is(err, upload.ErrDomain) || len(h.writes) != 0 {
		t.Fatal(h, err)
	}
}
