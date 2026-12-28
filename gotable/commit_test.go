package gotable

import (
	"bytes"
	"errors"
	"testing"
)

func TestStrictCommitStream(t *testing.T) {
	spec := executorExample()
	spec.Properties = []Property{ActionBefore("save", "send")}
	spec.Progress = []ProgressRule{Within(1, "declined")}
	var doc bytes.Buffer
	if err := spec.Write(&doc); err != nil {
		t.Fatal(err)
	}
	start := func() *MonitorPair {
		t.Helper()
		m, err := StartMonitorPair(doc.String(), "new", nil)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	snapshot := func(m *MonitorPair) []byte {
		t.Helper()
		b, err := m.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	pair, baseline := start(), start()
	if _, err := pair.StrictCommits("order", nil); !errors.Is(err, ErrUnverifiable) {
		t.Fatalf("nil lookup: %v", err)
	}
	ordinary, err := baseline.Commits("order")
	if err != nil {
		t.Fatal(err)
	}
	const action = "GoOrder.Action."
	first := CommitRecord{
		Workflow: "order", Operation: "reserve", Revision: 1,
		Before: "GoOrder.State.New", Event: "GoOrder.Event.Reserve", State: "GoOrder.State.Declined",
		Result: "SoldOut", Actions: []string{action + "Save", action + "Save", action + "Send"},
	}
	second := CommitRecord{
		Workflow: "order", Operation: "retry", Revision: 2,
		Before: first.State, Event: "GoOrder.Event.Retry", State: first.State,
		Result: "SoldOut", Actions: []string{action + "Send"},
	}
	prior := first
	var lookupErr error
	calls := 0
	strict, err := pair.StrictCommits("order", func(workflow string, revision uint64) (*CommitRecord, error) {
		calls++
		if workflow != first.Workflow || revision != first.Revision {
			t.Fatalf("unexpected lookup %q at %d", workflow, revision)
		}
		return &prior, lookupErr
	})
	if err != nil {
		t.Fatal(err)
	}
	report := func(s *CommitStream, r CommitRecord) error {
		return s.ObserveCommit(r.Workflow, r.Operation, r.Revision, r.Before, r.Event, r.State, r.Result, r.Actions)
	}
	if err := report(strict, second); !errors.Is(err, ErrRevisionGap) {
		t.Fatal(err)
	}
	for _, r := range []CommitRecord{first, second} {
		if err := report(ordinary, r); err != nil {
			t.Fatal(err)
		}
		if err := report(strict, r); err != nil {
			t.Fatal(err)
		}
		if calls != 0 || !bytes.Equal(snapshot(pair), snapshot(baseline)) {
			t.Fatalf("fresh revision %d diverged", r.Revision)
		}
	}
	saved := snapshot(pair)
	if err := report(strict, first); err != nil {
		t.Fatal(err)
	}
	changed := first
	changed.Result = "NoReply"
	if err := report(ordinary, changed); err != nil {
		t.Fatalf("ordinary replay must continue to trust the log: %v", err)
	}
	if err := report(strict, changed); !errors.Is(err, ErrRevisionConflict) || !errors.Is(err, ErrDiverged) {
		t.Fatal(err)
	}
	prior.Workflow = "other"
	if err := report(strict, first); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal(err)
	}
	prior = second
	if err := report(strict, first); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal(err)
	}
	prior, lookupErr = first, errors.New("store unavailable")
	if err := report(strict, first); !errors.Is(err, ErrUnverifiable) || !errors.Is(err, lookupErr) {
		t.Fatal(err)
	}
	if calls != 5 || !bytes.Equal(saved, snapshot(pair)) {
		t.Fatalf("lookups %d, memory %+v", calls, pair.Memory())
	}
}
