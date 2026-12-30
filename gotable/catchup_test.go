package gotable

import (
	"bytes"
	"errors"
	"math"
	"slices"
	"testing"
)

func renewalLog(t *testing.T) (string, []CommitRecord) {
	t.Helper()
	tab := Table[string, string, string]{
		Name: "Renew", Initial: "a", States: []string{"a", "b", "c", "d"}, Events: []string{"request", "pay", "finish"},
		Actions: []string{"save", "send"},
		Rows: []Row[string, string, string]{
			{"a", "request", "b", []string{"save", "save"}},
			{"b", "pay", "c", []string{"save", "send"}},
			{"c", "finish", "d", nil},
		},
		Outcomes:   []Outcome[string, string]{{"a", "request", "Pending"}, {"b", "pay", "Paid"}, {"c", "finish", "Done"}},
		Properties: []Property{ActionBefore("save", "send")},
		Progress:   []ProgressRule{After("request", Within(2, "d"))},
		Executor:   &Executor[string]{Phases: []ActionPhase[string]{{"save", Transactional}, {"send", AfterCommit}}},
	}
	const state, event, action = "GoRenew.State.", "GoRenew.Event.", "GoRenew.Action."
	return testDocument(t, tab), []CommitRecord{
		{"sub", "first", 1, state + "A", event + "Request", state + "B", "Pending", []string{action + "Save", action + "Save"}},
		{"sub", "second", 2, state + "B", event + "Pay", state + "C", "Paid", []string{action + "Save", action + "Send"}},
		{"sub", "third", 3, state + "C", event + "Finish", state + "D", "Done", nil},
	}
}

func newStream(t *testing.T, doc string, lookup CommitLookup) *CommitStream {
	t.Helper()
	pair, err := StartMonitorPair(doc, "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := pair.StrictCommits("sub", lookup)
	if err != nil || s.Position() != 0 || s.Memory().State != "a" {
		t.Fatalf("initial stream %v: %v", s, err)
	}
	return s
}

func streamSnapshot(t *testing.T, s *CommitStream) []byte {
	t.Helper()
	position := s.Position()
	raw, err := s.Checkpoint()
	if err != nil || len(raw) == 0 || s.Position() != position {
		t.Fatalf("checkpoint at revision %d: %v", position, err)
	}
	return raw
}

func reportDecision(s *CommitStream, r CommitRecord) error {
	return s.ObserveCommit(r.Workflow, r.Operation, r.Revision, r.Before, r.Event, r.State, r.Result, r.Actions)
}

func TestCatchUpBoundedPages(t *testing.T) {
	doc, log := renewalLog(t)
	var reads []uint64
	lookup := func(workflow string, revision uint64) (*CommitRecord, error) {
		if workflow != "sub" || revision == 0 || revision > 3 {
			t.Fatal(workflow, revision)
		}
		reads = append(reads, revision)
		return &log[revision-1], nil
	}
	clean := newStream(t, doc, lookup)
	images := [][]byte{streamSnapshot(t, clean)}
	for i, r := range log {
		if err := reportDecision(clean, r); err != nil {
			t.Fatal(err)
		}
		images = append(images, streamSnapshot(t, clean))
		mem := clean.Memory()
		if !mem.Flags[0] || mem.Progress[0].Remaining != uint(2-i) {
			t.Fatal(mem)
		}
	}
	for _, limit := range []int{1, 2, 3, math.MaxInt} {
		reads = nil
		s := newStream(t, doc, lookup)
		if err := reportDecision(s, log[2]); !errors.Is(err, ErrRevisionGap) {
			t.Fatal(err)
		}
		for s.Position() < 3 {
			want := min(3, s.Position()+uint64(limit))
			pos, err := s.CatchUp(3, limit)
			if err != nil || pos != want || !bytes.Equal(streamSnapshot(t, s), images[want]) {
				t.Fatal(limit, pos, err)
			}
			s, err = RestoreCommitStream(doc, "sub", streamSnapshot(t, s), pos, lookup)
			if err != nil || !bytes.Equal(streamSnapshot(t, s), images[want]) {
				t.Fatal("restore", err)
			}
		}
		if pos, err := s.CatchUp(2, 1); err != nil || pos != 3 || !slices.Equal(reads, []uint64{1, 2, 3}) {
			t.Fatal(pos, reads, err)
		}
		if err := reportDecision(s, log[2]); err != nil {
			t.Fatal(err)
		}
		conflict := log[2]
		conflict.Operation = "different"
		if err := reportDecision(s, conflict); !errors.Is(err, ErrRevisionConflict) || !bytes.Equal(streamSnapshot(t, s), images[3]) {
			t.Fatal(err)
		}
	}
}

func TestCatchUpStopsAtVerifiedPrefix(t *testing.T) {
	doc, log := renewalLog(t)
	unavailable := errors.New("offline")
	cases := []struct {
		name   string
		mutate func(*CommitRecord)
		want   error
	}{
		{"missing", nil, ErrUnverifiable}, {"storage", nil, unavailable},
		{"other workflow", func(r *CommitRecord) { r.Workflow = "different" }, ErrRevisionConflict},
		{"repeated", func(r *CommitRecord) { r.Revision = 1 }, ErrRevisionConflict},
		{"gap", func(r *CommitRecord) { r.Revision = 3 }, ErrRevisionConflict},
		{"empty operation", func(r *CommitRecord) { r.Operation = "" }, ErrDiverged},
		{"wrong source", func(r *CommitRecord) { r.Before = r.State }, ErrDiverged},
		{"disabled", func(r *CommitRecord) { r.Event = log[2].Event }, ErrDiverged},
		{"target", func(r *CommitRecord) { r.State = r.Before }, ErrDiverged},
		{"reply", func(r *CommitRecord) { r.Result = "Pending" }, ErrDiverged},
		{"actions", func(r *CommitRecord) { r.Actions = log[0].Actions }, ErrDiverged},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			broken := true
			lookup := func(_ string, revision uint64) (*CommitRecord, error) {
				r := log[revision-1]
				if broken && revision == 3 {
					t.Fatal("read beyond invalid revision")
				}
				if broken && revision == 2 {
					if tc.want == unavailable {
						return nil, unavailable
					}
					if tc.mutate == nil {
						return nil, nil
					}
					tc.mutate(&r)
				}
				return &r, nil
			}
			s := newStream(t, doc, lookup)
			pos, err := s.CatchUp(3, 3)
			if pos != 1 || !errors.Is(err, tc.want) || tc.want == unavailable && !errors.Is(err, ErrUnverifiable) {
				t.Fatal(pos, err)
			}
			want := newStream(t, doc, lookup)
			if err := reportDecision(want, log[0]); err != nil || !bytes.Equal(streamSnapshot(t, want), streamSnapshot(t, s)) {
				t.Fatal("partial write", err)
			}
			broken = false
			if pos, err := s.CatchUp(3, 2); err != nil || pos != 3 {
				t.Fatal(pos, err)
			}
		})
	}
}

func TestCommitCheckpointBinding(t *testing.T) {
	doc, _ := renewalLog(t)
	lookup := func(string, uint64) (*CommitRecord, error) { t.Fatal("unexpected lookup"); return nil, nil }
	p, err := StartMonitorPair(doc, "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	unbound, err := p.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	s, err := p.Commits("sub")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CatchUp(1, 1); !errors.Is(err, ErrUnverifiable) {
		t.Fatal(err)
	}
	bound := streamSnapshot(t, s)
	for _, tc := range []struct {
		workflow string
		raw      []byte
		pos      uint64
	}{
		{"other", bound, 0}, {"sub", bound, 1}, {"sub", unbound, 0}, {"sub", bound[:len(bound)-1], 0},
	} {
		if _, err := RestoreCommitStream(doc, tc.workflow, tc.raw, tc.pos, lookup); !errors.Is(err, ErrCheckpoint) {
			t.Fatal(err)
		}
	}
	if _, err := RestoreCommitStream(doc, "sub", bound, 0, nil); !errors.Is(err, ErrUnverifiable) {
		t.Fatal(err)
	}
	restored, err := RestoreMonitorPair(doc, bound, 0)
	if err != nil {
		t.Fatal(err)
	}
	migrated, err := MigrateMonitorPair(doc, doc, bound, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range []*MonitorPair{p, restored, migrated} {
		if _, err := pair.Commits("other"); !errors.Is(err, ErrCheckpoint) {
			t.Fatal(err)
		}
		strict, err := pair.StrictCommits("sub", lookup)
		if err != nil {
			t.Fatal(err)
		}
		for _, limit := range []int{-1, 0} {
			if pos, err := strict.CatchUp(1, limit); err == nil || pos != 0 {
				t.Fatal(pos, err)
			}
		}
	}
}
