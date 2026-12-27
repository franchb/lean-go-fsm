package checkpoint

import (
	"errors"
	"math"
	"testing"
)

func load(t *testing.T, r *Reader, rows ...Occurrence) {
	t.Helper()
	if err := r.Batch(rows); err != nil {
		t.Fatal(err)
	}
}

func issue(t *testing.T, r *Reader, pos uint64, fresh bool) Ticket {
	t.Helper()
	got, sent, err := r.Submit(pos)
	if err != nil || sent != fresh {
		t.Fatalf("submit %d: ticket %+v, fresh %t (want %t), err %v", pos, got, sent, fresh, err)
	}
	return got
}

func expect(t *testing.T, r *Reader, saved, prefix, whole uint64) {
	t.Helper()
	if got, ok := r.Saved(); !ok || got != saved {
		t.Fatalf("saved = %d, %t, want %d, true", got, ok, saved)
	}
	for policy, want := range map[Policy]uint64{ReadyPrefix: prefix, WholeBatch: whole} {
		if got, ok := r.Proposal(policy); got != want || ok != (want > saved) {
			t.Fatalf("policy %d: proposal = %d, %t, want %d, %t", policy, got, ok, want, want > saved)
		}
	}
}

func TestReceiptsRequireLiveSubmission(t *testing.T) {
	r := New(7, 5, 0)
	// Same ID at two positions. The position is part of the identity.
	load(t, r, Occurrence{10, 3}, Occurrence{20, 3})
	if r.Receive(Ticket{7, 10, 3, 0}, Confirmed) {
		t.Fatal("credited an unsubmitted record")
	}
	a, b := issue(t, r, 10, true), issue(t, r, 20, true)
	if !r.Receive(b, Confirmed) || !r.Receive(a, TimedOut) || issue(t, r, 10, false) != a {
		t.Fatal("lost a pending attempt")
	}
	for _, stale := range []Ticket{{8, 10, 3, 1}, {7, 20, 3, 1}, {7, 10, 4, 1}, {7, 10, 3, 2}} {
		if r.Receive(stale, Confirmed) {
			t.Fatalf("accepted %+v", stale)
		}
	}
	if r.Receive(a, 0) || r.Receive(b, Failed) || !r.Receive(a, Failed) || r.Receive(a, Confirmed) {
		t.Fatal("accepted an invalid reply or changed a terminal result")
	}
	retry := issue(t, r, 10, true)
	if retry.Attempt != 3 || r.Receive(a, Confirmed) {
		t.Fatal("stale attempt filled the gap")
	}
	expect(t, r, 5, 5, 5)
	if !r.Receive(retry, Confirmed) {
		t.Fatal("fresh confirmation refused")
	}
	expect(t, r, 5, 20, 20)
}

func TestHiddenTailAndChangedBatch(t *testing.T) {
	r := New(0, 0, 0)
	a, b, c, x := Occurrence{1, 0}, Occurrence{2, 0}, Occurrence{3, 0}, Occurrence{2, 9}
	load(t, r, a, b, c)
	t1, t2, t3 := issue(t, r, 1, true), issue(t, r, 2, true), issue(t, r, 3, true)
	load(t, r, a)
	if _, _, err := r.Submit(2); err == nil {
		t.Fatal("submitted outside the current batch")
	}
	if !r.Receive(t1, Confirmed) || !r.Receive(t2, Confirmed) || !r.Receive(t3, Confirmed) {
		t.Fatal("could not wait on retained submissions")
	}
	expect(t, r, 0, 1, 1)
	load(t, r)
	expect(t, r, 0, 0, 0)
	load(t, r, a, b, c)
	expect(t, r, 0, 3, 3)
	load(t, r, a, x, c)
	load(t, r, a, b, c)
	if issue(t, r, 2, true) == t2 || issue(t, r, 3, true) == t3 || r.Receive(t2, Confirmed) || r.Receive(t3, Confirmed) {
		t.Fatal("changing back revived old evidence")
	}
	expect(t, r, 0, 1, 0)
}

func TestInvalidBatchIsAtomicAndTicketsNeverWrap(t *testing.T) {
	r := New(1, 1, math.MaxUint64-1)
	rows := []Occurrence{{2, 1}, {math.MaxUint64, 2}}
	load(t, r, rows...)
	rows[0].ID = 9
	for _, bad := range [][]Occurrence{{{1, 0}}, {{2, 2}, {2, 3}}, {{5, 1}, {3, 2}}} {
		if err := r.Batch(bad); err == nil {
			t.Fatalf("accepted unordered or consumed batch %+v", bad)
		}
	}
	last := issue(t, r, 2, true)
	if last.ID != 1 || last.Attempt != math.MaxUint64 || !r.Receive(last, Confirmed) {
		t.Fatalf("invalidated original record: %+v", last)
	}
	if _, _, err := r.Submit(math.MaxUint64); err == nil {
		t.Fatal("attempt counter wrapped")
	}
	expect(t, r, 1, 2, 1)
}

func TestUnknownRequiresSettledReadback(t *testing.T) {
	for _, persisted := range []uint64{4, 10} {
		r := New(2, 4, 0)
		load(t, r, Occurrence{10, 1}, Occurrence{20, 2})
		r.Receive(issue(t, r, 10, true), Confirmed)
		b := issue(t, r, 20, true)
		if err := r.Save(ReadyPrefix, func(p uint64) SaveResult {
			if p != 10 {
				t.Fatalf("writing %d", p)
			}
			return SaveUnknown
		}); err != ErrUnknown {
			t.Fatal(err)
		}
		checkFrozen(t, r, b)
		if err := r.ReadBack(2, persisted); err != nil {
			t.Fatal(err)
		}
		expect(t, r, persisted, 10, persisted)
		if r.ReadBack(2, 10) == nil || !r.Receive(b, Confirmed) {
			t.Fatal("unexpected second readback or loss of pending tail")
		}
		expect(t, r, persisted, 20, 20)
	}
}

func TestSaveOnlyWritesAnAdvance(t *testing.T) {
	r := New(1, 0, 0)
	load(t, r, Occurrence{1, 1}, Occurrence{2, 2})
	r.Receive(issue(t, r, 1, true), Confirmed)
	calls := 0
	write := func(p uint64) SaveResult {
		calls++
		if p != 1 {
			t.Fatalf("unexpected write %d", p)
		}
		if calls == 1 {
			return SaveFailed
		}
		return SaveConfirmed
	}
	if r.Save(WholeBatch, write) != ErrNoAdvance || r.Save(Policy(99), write) == nil || r.Save(ReadyPrefix, nil) == nil || calls != 0 {
		t.Fatal("invalid request reached the store")
	}
	if r.Save(ReadyPrefix, write) != ErrSaveFailed {
		t.Fatal("definite failure lost")
	}
	expect(t, r, 0, 1, 0)
	if err := r.Save(ReadyPrefix, write); err != nil {
		t.Fatal(err)
	}
	expect(t, r, 1, 1, 1)
	if r.Save(ReadyPrefix, write) != ErrNoAdvance || calls != 2 {
		t.Fatal("repeated save")
	}
}

func TestRestartDoesNotReviveAttempt(t *testing.T) {
	first := New(8, 0, 0)
	row := Occurrence{1, 42}
	load(t, first, row)
	old := issue(t, first, 1, true)
	reopened := New(8, 0, old.Attempt)
	load(t, reopened, row)
	current := issue(t, reopened, 1, true)
	if reopened.Receive(old, Confirmed) || !reopened.Receive(current, Confirmed) {
		t.Fatal("confused attempts across restart")
	}
	if p, ok := reopened.Proposal(Policy(99)); p != 0 || ok {
		t.Fatal("unknown policy allowed an advance")
	}
	expect(t, reopened, 0, 1, 1)
}

func checkFrozen(t *testing.T, r *Reader, b Ticket) {
	t.Helper()
	if r.Batch(nil) != ErrUnknown || r.Receive(b, Confirmed) || r.Save(ReadyPrefix, nil) != ErrUnknown {
		t.Fatal("reader unfrozen before readback")
	}
	if _, _, err := r.Submit(20); err != ErrUnknown {
		t.Fatal(err)
	}
	for _, pair := range [][2]uint64{{3, 10}, {2, 3}, {2, 7}, {2, 20}} {
		if !errors.Is(r.ReadBack(pair[0], pair[1]), ErrUnknown) {
			t.Fatalf("accepted invalid readback %v", pair)
		}
	}
	if p, ok := r.Proposal(ReadyPrefix); p != 0 || ok {
		t.Fatalf("offered %d before authoritative readback", p)
	}
	if p, ok := r.Saved(); p != 0 || ok {
		t.Fatalf("assumed position %d before authoritative readback", p)
	}
}
