package typedexecutor_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"

	m "example.org/typedexecutor/machine"
	"example.org/typedexecutor/upload"
)

// One workflow. Marshal the whole record for restart, including the delivery
// cursor, local writes and the application's state ID (--snapshot=none).
type savedUpload struct {
	State    string
	Revision uint64
	Receipts map[string]*m.CommandReceipt
	Plans    map[string]*upload.EffectPlan
	Writes   []upload.Fields
}

type commandStore struct {
	mu     sync.Mutex
	record savedUpload
}

// The lock serializes the authoritative lookup, local mutations and insert.
func (db *commandStore) submit(t *testing.T, id string, value upload.Input) (upload.CommandProposal, error) {
	t.Helper()
	db.mu.Lock()
	defer db.mu.Unlock()
	r := &db.record
	states := []m.State{m.StateActiveV1V1(), m.StateActiveV1V3(), m.StateActiveV2V1()}
	index := slices.IndexFunc(states, func(s m.State) bool { return s.String() == r.State })
	if index < 0 {
		t.Fatalf("unknown state %q", r.State)
	}
	q := upload.CommandRequest{Workflow: "upload-9", Operation: id, Input: value}
	old := r.Receipts[id]
	evidence := m.CommandEvidence{Recorded: old, CanStage: old == nil}
	local := new(handler)
	p, err := upload.StageCommand(t.Context(), q, evidence, states[index], r.Revision+1, local)
	if err != nil || old != nil || p.Receipt == nil {
		if p.Plan != nil || len(local.calls) != 0 || err != nil && p.Receipt != nil {
			t.Fatalf("unexpected work on %s: %+v %+v %v", id, p, local.calls, err)
		}
		return p, err
	}
	if p.Plan == nil || p.Plan.Validate() != nil || p.Receipt.Revision != r.Revision+1 || p.Receipt.Before != r.State {
		t.Fatalf("invalid write %+v", p)
	}
	r.Receipts[id], r.Plans[id] = p.Receipt, p.Plan
	r.State, r.Revision = p.Receipt.State, p.Receipt.Revision
	for _, c := range local.calls {
		r.Writes = append(r.Writes, c.args)
	}
	return p, nil
}

func saveAfterAdvance(t *testing.T, bind func(m.DeliveryKey) upload.ExternalHandlers) ([]byte, *m.CommandReceipt) {
	t.Helper()
	db := &commandStore{record: savedUpload{State: m.Initial().String(), Receipts: map[string]*m.CommandReceipt{}, Plans: map[string]*upload.EffectPlan{}}}
	queued, err := db.submit(t, "queue-1", upload.Queue(input))
	if err != nil || queued.Plan == nil || queued.Receipt.State != m.StateActiveV1V3().String() ||
		string(queued.Receipt.Input) != "tuple/v1\x00part\x00attempt\x00queueV1V2" || queued.Receipt.ExternalCount != 4 {
		t.Fatal(queued, err)
	}
	advanced, err := queued.Plan.DeliverNext(t.Context(), bind)
	if err != nil || advanced.Plan.Next != 1 {
		t.Fatal(advanced, err)
	}
	db.record.Plans["queue-1"] = &advanced
	if _, err = db.submit(t, "advance", upload.Advance(later)); err != nil {
		t.Fatal(err)
	}
	snapshot, err := json.Marshal(db.record)
	if err != nil {
		t.Fatal(err)
	}

	return snapshot, queued.Receipt
}

func TestTypedCommandRestart(t *testing.T) {
	provider := new(handler)
	bind := func(m.DeliveryKey) upload.ExternalHandlers { return provider }
	snapshot, original := saveAfterAdvance(t, bind)

	// The caller lost the original response. The restarted store has only
	// the serialized record. Both competing retries must see revision 1.
	db := new(commandStore)
	if err := json.Unmarshal(snapshot, &db.record); err != nil {
		t.Fatal(err)
	}
	t.Run("retries", func(t *testing.T) {
		for _, name := range []string{"first", "second"} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				p, err := db.submit(t, "queue-1", upload.Queue(input))
				if err != nil || p.Plan != nil || !reflect.DeepEqual(p.Receipt, original) {
					t.Fatal(p, err)
				}
			})
		}
	})
	if _, err := db.submit(t, "queue-1", upload.Queue(later)); !errors.Is(err, m.ErrCommandConflict) {
		t.Fatalf("swapped part and attempt: %v", err)
	}
	saved := db.record.Plans["queue-1"]
	if db.record.Revision != 2 || db.record.State != m.StateActiveV2V1().String() ||
		!slices.Equal(db.record.Writes, []upload.Fields{before}) || saved.Plan.Next != 1 ||
		!slices.Equal(saved.Arguments, []upload.Fields{input, input, before, after}) {
		t.Fatal(db.record)
	}
	now, err := json.Marshal(db.record)
	if err != nil || !slices.Equal(now, snapshot) {
		t.Fatalf("retries changed store: %s %v", now, err)
	}
	for saved.Plan.Next < len(saved.Arguments) {
		next, err := saved.DeliverNext(t.Context(), bind)
		if err != nil {
			t.Fatal(err)
		}
		saved = &next
	}
	want := []call{{"notify", input}, {"notify", input}, {"audit", before}, {"archive", after}}
	if !slices.Equal(provider.calls, want) {
		t.Fatal(provider.calls)
	}
}

func TestTypedCommandEvidence(t *testing.T) {
	q := upload.CommandRequest{Workflow: "upload-9", Operation: "queue-1", Input: upload.Queue(input)}
	encoded, err := q.MachineRequest()
	if err != nil || encoded.Event != m.EventQueueV1V2() || encoded.Workflow != q.Workflow || encoded.Operation != q.Operation ||
		string(encoded.Input) != "tuple/v1\x00part\x00attempt\x00queueV1V2" {
		t.Fatal(encoded, err)
	}
	localFailure := errors.New("local write failed")
	local := &handler{fail: localFailure}
	stale := &m.CommandReceipt{Workflow: q.Workflow, Operation: q.Operation, Event: m.EventQueueV1V2().String(), Revision: 1, Input: []byte("different schema")}
	for _, tc := range []struct {
		input    upload.Input
		evidence m.CommandEvidence
		want     error
	}{
		{q.Input, m.CommandEvidence{}, m.ErrUnresolved},
		{q.Input, m.CommandEvidence{Recorded: stale}, m.ErrCommandConflict},
		{upload.Queue{}, m.CommandEvidence{CanStage: true}, upload.ErrDomain},
		{upload.Ignore(input), m.CommandEvidence{CanStage: true}, nil},
		{q.Input, m.CommandEvidence{CanStage: true}, localFailure},
	} {
		q.Input = tc.input
		p, err := upload.StageCommand(t.Context(), q, tc.evidence, m.Initial(), 1, local)
		if !errors.Is(err, tc.want) || p.Receipt != nil || p.Plan != nil {
			t.Fatal(tc, p, err)
		}
	}
	if !slices.Equal(local.calls, []call{{"record", before}}) {
		t.Fatal(local.calls)
	}
}
