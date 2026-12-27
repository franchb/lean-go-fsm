// Package checkpoint_test exercises a single reader with at most three records
// per poll. The source, sink and cursor store are controlled by the application.
package checkpoint_test

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	cp "github.com/franchb/lean-go-fsm/checkpoint"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

const generation = 7
const initial = 5

var (
	a = cp.Occurrence{Position: 10, ID: 'A'}
	b = cp.Occurrence{Position: 20, ID: 'B'}
	c = cp.Occurrence{Position: 30, ID: 'C'}
	x = cp.Occurrence{Position: 20, ID: 'X'}

	a1 = ticket(a, 1)
	b2 = ticket(b, 2)
	c3 = ticket(c, 3)
)

func ticket(o cp.Occurrence, n uint64) cp.Ticket {
	return cp.Ticket{Generation: generation, Position: o.Position, ID: o.ID, Attempt: n}
}

// Keep calls and successful sink replies independently of the reader. The
// cursor has its own file, so a lost save reply can leave either value there.
type audit struct {
	Attempts, Confirmations []cp.Ticket
	Saves                   []uint64
}

func store(t *testing.T, dir, name string, v any) {
	t.Helper()
	path := filepath.Join(dir, name)
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("encode %s: %v", name, err)
	}
	if err := os.WriteFile(path+".next", data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".next", path); err != nil {
		t.Fatal(err)
	}
}

func load[T any](t *testing.T, dir, name string) T {
	t.Helper()
	var v T
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err == nil {
		err = json.Unmarshal(data, &v)
	}
	if err != nil {
		t.Fatalf("load %s: %v", name, err)
	}
	return v
}

func setup(t *testing.T) string {
	dir := t.TempDir()
	store(t, dir, "cursor", initial)
	store(t, dir, "audit", audit{})
	return dir
}

type reader struct {
	*cp.Reader
	t        *testing.T
	dir, bug string
	pause    func(fsmtest.RecoveryPoint)
}

func reopen(t *testing.T, dir string) *reader {
	cursor := load[uint64](t, dir, "cursor")
	attempts := load[audit](t, dir, "audit").Attempts
	var last uint64
	if len(attempts) > 0 {
		last = attempts[len(attempts)-1].Attempt
	}
	return &reader{Reader: cp.New(generation, cursor, last), t: t, dir: dir}
}

func (r *reader) poll(records ...cp.Occurrence) {
	// This source guarantees a complete poll, but can return it out of order.
	slices.SortFunc(records, func(x, y cp.Occurrence) int { return cmp.Compare(x.Position, y.Position) })
	if err := r.Batch(records); err != nil {
		r.t.Fatal(err)
	}
	for _, o := range records {
		ticket, fresh, err := r.Submit(o.Position)
		if err != nil {
			r.t.Fatal(err)
		}
		if fresh {
			log := load[audit](r.t, r.dir, "audit")
			log.Attempts = append(log.Attempts, ticket)
			store(r.t, r.dir, "audit", log)
		}
	}
}

func (r *reader) reply(ticket cp.Ticket, result cp.Receipt) {
	if result == cp.Confirmed {
		log := load[audit](r.t, r.dir, "audit")
		log.Confirmations = append(log.Confirmations, ticket)
		store(r.t, r.dir, "audit", log)
		if r.bug == "match only position" {
			for _, attempt := range log.Attempts {
				if attempt.Position == ticket.Position {
					ticket = attempt
				}
			}
		}
	}
	r.Receive(ticket, result)
}

var (
	beforeSave = fsmtest.NamedPoint("before-cursor-write")
	afterSave  = fsmtest.NamedPoint("after-cursor-write")
)

func (r *reader) save(policy cp.Policy, write bool, reply cp.SaveResult) error {
	return r.Save(policy, func(position uint64) cp.SaveResult {
		log := load[audit](r.t, r.dir, "audit")
		if r.bug == "skip gap" {
			position = log.Confirmations[len(log.Confirmations)-1].Position
		}
		log.Saves = append(log.Saves, position)
		store(r.t, r.dir, "audit", log)
		if r.pause != nil {
			r.pause(beforeSave)
		}
		if write {
			store(r.t, r.dir, "cursor", position)
		}
		if r.pause != nil {
			r.pause(afterSave)
		}
		if r.bug == "assume success" && reply == cp.SaveUnknown {
			return cp.SaveConfirmed
		}
		return reply
	})
}

func (r *reader) check(step string, policy cp.Policy, want fsmtest.CheckpointObservation, mismatch string) {
	r.t.Helper()
	log := load[audit](r.t, r.dir, "audit")
	got := fsmtest.CheckpointObservation{
		Attempts: log.Attempts, Confirmations: log.Confirmations, Saves: log.Saves,
		Stored: load[uint64](r.t, r.dir, "cursor"),
	}
	got.Proposal, got.Advance = r.Proposal(policy)
	got.Saved, got.Known = r.Saved()
	err := fsmtest.CheckCheckpoint(step, want, got)
	if mismatch == "" {
		if err != nil {
			r.t.Fatal(err)
		}
		return
	}
	message := `checkpoint "` + step + `": ` + mismatch
	if err == nil || err.Error() != message {
		r.t.Fatalf("got %v, want first divergence at %s", err, message)
	}
}

func gap() fsmtest.CheckpointObservation {
	return fsmtest.CheckpointObservation{
		Attempts: []cp.Ticket{a1, b2, c3}, Confirmations: []cp.Ticket{a1, c3},
		Proposal: 10, Advance: true, Saved: initial, Known: true, Stored: initial,
	}
}

func (r *reader) timeout() {
	r.poll(a, b, c)
	r.reply(a1, cp.Confirmed)
	r.reply(b2, cp.TimedOut)
	r.reply(c3, cp.Confirmed)
}

func TestPartialConfirmation(t *testing.T) {
	for _, outcome := range []string{"late success", "failed", "skip gap"} {
		t.Run(outcome, func(t *testing.T) {
			r := reopen(t, setup(t))
			r.timeout()
			want := gap()
			r.check("timeout", cp.ReadyPrefix, want, "")
			r.poll(a, b, c)
			r.check("wait again", cp.ReadyPrefix, want, "")
			switch outcome {
			case "late success":
				r.reply(b2, cp.Confirmed)
				want.Confirmations = append(want.Confirmations, b2)
				want.Proposal = 30
				r.check("coalesce", cp.ReadyPrefix, want, "")
			case "failed":
				r.reply(b2, cp.Failed)
				r.check("definite failure", cp.ReadyPrefix, want, "")
			case "skip gap":
				r.bug = outcome
			}
			if err := r.save(cp.ReadyPrefix, true, cp.SaveConfirmed); err != nil {
				t.Fatal(err)
			}
			want.Saves = []uint64{want.Proposal}
			want.Saved, want.Stored, want.Advance = want.Proposal, want.Proposal, false
			mismatch := ""
			if r.bug != "" {
				mismatch = "saves [30], want [10]"
			}
			r.check("prefix write", cp.ReadyPrefix, want, mismatch)
			if outcome == "failed" {
				r.poll(b, c)
				fresh := ticket(b, 4)
				want.Attempts = append(want.Attempts, fresh)
				r.check("retry only B", cp.ReadyPrefix, want, "")
				r.reply(fresh, cp.Confirmed)
				want.Confirmations = append(want.Confirmations, fresh)
				want.Proposal, want.Advance = 30, true
				r.check("coalesce after retry", cp.ReadyPrefix, want, "")
			}
		})
	}
}

func TestSplitRetry(t *testing.T) {
	r := reopen(t, setup(t))
	r.poll(a, b, c)
	r.reply(a1, cp.Confirmed)
	r.reply(b2, cp.Confirmed)
	r.poll(a)
	want := gap()
	want.Confirmations = []cp.Ticket{a1, b2}
	r.check("smaller batch", cp.WholeBatch, want, "")
	if err := r.save(cp.WholeBatch, true, cp.SaveConfirmed); err != nil {
		t.Fatal(err)
	}
	r.poll(b, c)
	want.Saves = []uint64{10}
	want.Saved, want.Stored, want.Proposal = 10, 10, 20
	r.check("reuse B", cp.ReadyPrefix, want, "")
	r.reply(c3, cp.Confirmed)
	want.Confirmations = append(want.Confirmations, c3)
	want.Proposal = 30
	r.check("finish retry", cp.WholeBatch, want, "")
}

func TestChangedOccurrence(t *testing.T) {
	for _, tc := range []struct{ bug, mismatch string }{
		{"", ""},
		{"match only position", "proposal (20, true), want (10, true)"},
	} {
		t.Run(cmp.Or(tc.bug, "exact ticket"), func(t *testing.T) {
			r := reopen(t, setup(t))
			r.bug = tc.bug
			r.timeout()
			r.poll(a, x, c)
			x4, c5 := ticket(x, 4), ticket(c, 5)
			want := gap()
			want.Attempts = append(want.Attempts, x4, c5)
			r.check("replace suffix", cp.ReadyPrefix, want, "")
			r.reply(b2, cp.Confirmed)
			want.Confirmations = append(want.Confirmations, b2)
			r.check("late B for X", cp.ReadyPrefix, want, tc.mismatch)
			if tc.bug == "" {
				r.reply(x4, cp.Confirmed)
				want.Confirmations = append(want.Confirmations, x4)
				want.Proposal = 20
				r.check("need fresh C", cp.ReadyPrefix, want, "")
			}
		})
	}
}

func TestUncertainSave(t *testing.T) {
	for _, tc := range []struct {
		name, bug string
		write     bool
	}{
		{"not applied", "", false},
		{"applied", "", true},
		{"lost reply credited", "assume success", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := reopen(t, setup(t))
			r.bug = tc.bug
			r.timeout()
			if err := r.save(cp.ReadyPrefix, false, cp.SaveFailed); !errors.Is(err, cp.ErrSaveFailed) {
				t.Fatalf("failed save: %v", err)
			}
			want := gap()
			want.Saves = []uint64{10}
			r.check("failed save", cp.ReadyPrefix, want, "")
			err := r.save(cp.ReadyPrefix, tc.write, cp.SaveUnknown)
			want.Saves = append(want.Saves, 10)
			want.Saved, want.Known, want.Proposal, want.Advance = 0, false, 0, false
			if tc.write {
				want.Stored = 10
			}
			if tc.bug != "" {
				r.check("lost reply", cp.ReadyPrefix, want, "proposal (10, false), want (0, false)")
				return
			}
			if !errors.Is(err, cp.ErrUnknown) {
				t.Fatalf("lost reply: %v", err)
			}
			if err := r.save(cp.ReadyPrefix, true, cp.SaveConfirmed); !errors.Is(err, cp.ErrUnknown) {
				t.Fatalf("expected blocked save: %v", err)
			}
			r.check("lost reply", cp.ReadyPrefix, want, "")
			if err := r.ReadBack(generation, load[uint64](t, r.dir, "cursor")); err != nil {
				t.Fatal(err)
			}
			want.Saved, want.Known, want.Proposal, want.Advance = want.Stored, true, 10, !tc.write
			r.check("authoritative readback", cp.ReadyPrefix, want, "")
		})
	}
}

func TestWholeUnorderedPoll(t *testing.T) {
	r := reopen(t, setup(t))
	r.poll(c, a, b)
	r.reply(c3, cp.Confirmed)
	r.reply(a1, cp.Confirmed)
	r.reply(b2, cp.Failed)
	if err := r.save(cp.WholeBatch, true, cp.SaveConfirmed); !errors.Is(err, cp.ErrNoAdvance) {
		t.Fatalf("expected no advance: %v", err)
	}
	want := gap()
	want.Confirmations = []cp.Ticket{c3, a1}
	want.Proposal, want.Advance = initial, false
	r.check("whole batch", cp.WholeBatch, want, "")
}
