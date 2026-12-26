package typedexecutor_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	m "example.org/typedexecutor/machine"
	"example.org/typedexecutor/upload"
)

type call struct {
	method string
	args   upload.Fields
}

type handler struct {
	calls []call
	fail  error
}

func (h *handler) Record(_ context.Context, f upload.Fields) error {
	h.calls = append(h.calls, call{"record", f})
	return h.fail
}

func (h *handler) Notify(_ context.Context, f upload.Fields) error {
	h.calls = append(h.calls, call{"notify", f})
	return h.fail
}

func (h *handler) Audit(_ context.Context, f upload.Fields) error {
	h.calls = append(h.calls, call{"audit", f})
	return h.fail
}

func (h *handler) Archive(_ context.Context, f upload.Fields) error {
	h.calls = append(h.calls, call{"archive", f})
	return h.fail
}

var (
	before = upload.Fields{Part: 1, Attempt: 1}
	input  = upload.Fields{Part: 1, Attempt: 2}
	after  = upload.Fields{Part: 1, Attempt: 3}
	later  = upload.Fields{Part: 2, Attempt: 1}
)

func queue(t *testing.T) (m.State, upload.EffectPlan) {
	t.Helper()
	local := new(handler)
	d, p, err := upload.Stage(t.Context(), "upload-9", "queue-1", m.StateActiveV1V1(), upload.Queue(input), local)
	if err != nil || !d.Handled || d.State != m.StateActiveV1V3() || !slices.Equal(local.calls, []call{{"record", before}}) {
		t.Fatalf("decision=%+v local=%+v: %v", d, local.calls, err)
	}
	if !slices.Equal(p.Arguments, []upload.Fields{input, input, before, after}) || p.Plan.Next != 0 {
		t.Fatalf("staged %+v", p)
	}
	return d.State, p
}

func TestDeliveryAfterAdvance(t *testing.T) {
	state, plan := queue(t)
	saved, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	next, empty, err := upload.Stage(t.Context(), "upload-9", "advance", state, upload.Advance(later), nil)
	if err != nil || !next.Handled || next.State != m.StateActiveV2V1() || len(empty.Arguments) != 0 {
		t.Fatalf("advance %+v: %v", next, err)
	}

	var restored upload.EffectPlan
	if err := json.Unmarshal(saved, &restored); err != nil {
		t.Fatal(err)
	}
	provider := new(handler)
	var keys []m.DeliveryKey
	bind := func(k m.DeliveryKey) upload.ExternalHandlers {
		keys = append(keys, k)
		return provider
	}
	lost := errors.New("lost provider response")
	provider.fail = lost
	restored, err = restored.DeliverNext(t.Context(), bind)
	if !errors.Is(err, lost) || restored.Plan.Next != 0 {
		t.Fatalf("failed delivery advanced: %+v: %v", restored, err)
	}
	provider.fail = nil
	for i := range 4 {
		restored, err = restored.DeliverNext(t.Context(), bind)
		if err != nil || restored.Plan.Next != i+1 {
			t.Fatalf("ordinal %d: %+v: %v", i, restored, err)
		}
	}
	if _, err := restored.DeliverNext(t.Context(), bind); err == nil {
		t.Fatal("delivered past end")
	}
	want := []call{{"notify", input}, {"notify", input}, {"notify", input}, {"audit", before}, {"archive", after}}
	if !slices.Equal(provider.calls, want) || len(keys) != len(want) {
		t.Fatalf("provider=%+v keys=%+v", provider.calls, keys)
	}
	for i, ordinal := range []int{0, 0, 1, 2, 3} {
		if keys[i] != (m.DeliveryKey{Workflow: "upload-9", Operation: "queue-1", Ordinal: ordinal}) {
			t.Fatalf("delivery %d: %+v", i, keys[i])
		}
	}
}

func TestRejectCorruptPlanBeforeDelivery(t *testing.T) {
	for name, edit := range map[string]func(*upload.EffectPlan){
		"swapped fields": func(p *upload.EffectPlan) {
			a := &p.Arguments[0]
			a.Part, a.Attempt = a.Attempt, a.Part
		},
		"later payload": func(p *upload.EffectPlan) { p.Arguments[3] = later },
		"lost payload":  func(p *upload.EffectPlan) { p.Arguments = p.Arguments[1:] },
		"acknowledged":  func(p *upload.EffectPlan) { p.Plan.Next = 1; p.Arguments[0] = after },
		"wrong event":   func(p *upload.EffectPlan) { p.Event = m.EventQueueV2V1().String() },
		"disabled":      func(p *upload.EffectPlan) { p.Event = m.EventIgnoreV1V2().String() },
		"wrong source":  func(p *upload.EffectPlan) { p.Source = m.StateActiveV2V1().String() },
		"wrong action":  func(p *upload.EffectPlan) { p.Plan.Actions[0] = p.Plan.Actions[2] },
		"lost action":   func(p *upload.EffectPlan) { p.Plan.Actions = p.Plan.Actions[1:]; p.Arguments = p.Arguments[1:] },
	} {
		t.Run(name, func(t *testing.T) {
			_, p := queue(t)
			edit(&p)
			got, err := p.DeliverNext(t.Context(), func(m.DeliveryKey) upload.ExternalHandlers {
				t.Fatal("bound provider before validating saved arguments")
				return nil
			})
			if err == nil || got.Plan.Next != p.Plan.Next {
				t.Fatalf("accepted %+v: %v", got, err)
			}
		})
	}
}

func TestStageRefusalAndError(t *testing.T) {
	fail := errors.New("local failure")
	local := &handler{fail: fail}
	for _, tc := range []struct {
		input upload.Input
		err   error
	}{
		{upload.Ignore(input), nil},
		{upload.Queue{}, upload.ErrDomain},
		{upload.Queue(input), fail},
	} {
		d, p, err := upload.Stage(t.Context(), "upload-9", "queue-1", m.StateActiveV1V1(), tc.input, local)
		if !errors.Is(err, tc.err) || err == nil && d.Handled || len(p.Arguments) != 0 || p.Plan.Operation != "" {
			t.Fatalf("input=%+v decision=%+v plan=%+v: %v", tc.input, d, p, err)
		}
	}
	if !slices.Equal(local.calls, []call{{"record", before}}) {
		t.Fatalf("unexpected calls %+v", local.calls)
	}
}
