package fsmtest

import (
	"fmt"
	"slices"
	"sync"
)

// RevisionPolicy determines what happens on a matching retry with an old revision.
type RevisionPolicy uint8

const (
	ReceiptFirst  RevisionPolicy = iota // Return the saved decision.
	RevisionFirst                       // Report a stale revision even if the ID has a receipt.
)

// RevisionReply distinguishes a stale precondition from a refused event.
// Report a conflict as RevisionReply{Stale: true}. Return transport errors
// separately. A stale call has no decision or effects.
type RevisionReply struct {
	Stale, Handled bool
	Reply          string
}

// RevisionSnapshot records an immutable revision token and two cumulative
// ordered logs. Commits lists the command IDs that made durable writes.
type RevisionSnapshot[R comparable] struct {
	Observation
	Revision R
	Commits  []string
}

// RevisionAdapter connects a fresh instance to CheckRevisions. Send must be
// safe for two concurrent callers. Pass through the supplied token unchanged,
// without automatic retries. Restart reopens the same store.
type RevisionAdapter[R comparable] struct {
	Policy  RevisionPolicy
	Observe func() (RevisionSnapshot[R], error)
	Send    func(id, event string, expected R) (RevisionReply, error)
	Restart func() error
}

// RevisionCommand describes a command that changes the initial state if
// it wins. Retry describes this same command if it loses, then retries at
// the winner's revision. All action logs include the setup prefix.
type RevisionCommand struct {
	ID, Event string
	Reply     string
	After     Observation
	Retry     RevisionRetry
}

// RevisionRetry separates a durable commit (including a saved refusal)
// from the business decision reported to the client.
type RevisionRetry struct {
	Handled, Committed bool
	Reply              string
	After              Observation
}

// CheckRevisions exercises both winner orders and a concurrent race. Every
// run starts with two distinct IDs sharing a single revision. After restart
// it repeats the winner with the old revision and refreshes for the loser.
func CheckRevisions[R comparable](initial Observation, pair [2]RevisionCommand, fresh func() RevisionAdapter[R]) error {
	if fresh == nil || initial.State == "" || pair[0].ID == pair[1].ID {
		return fmt.Errorf("fsmtest: expected a factory, an initial state and two distinct command IDs")
	}
	for _, c := range pair {
		if c.ID == "" || c.Event == "" || c.After.State == "" || c.After.State == initial.State || c.Retry.After.State == "" {
			return fmt.Errorf("fsmtest: expected a state-changing command and retry for %q", c.ID)
		}
	}
	for first, name := range []string{pair[0].ID + " first", pair[1].ID + " first", "concurrent"} {
		if err := fresh().checkPair(initial, pair, first); err != nil {
			return fmt.Errorf("fsmtest: %s: %w", name, err)
		}
	}
	return nil
}

func (a RevisionAdapter[R]) checkPair(initial Observation, pair [2]RevisionCommand, first int) error {
	if a.Observe == nil || a.Send == nil || a.Restart == nil || a.Policy > RevisionFirst {
		return fmt.Errorf("missing revision callback or invalid retry policy")
	}
	before, err := a.Observe()
	if err != nil {
		return fmt.Errorf("initial observation: %w", err)
	}
	if before.State != initial.State || !slices.Equal(before.Actions, initial.Actions) {
		return fmt.Errorf("initial observation: got %+v, want %+v", before.Observation, initial)
	}
	for _, c := range pair {
		if slices.Contains(before.Commits, c.ID) {
			return fmt.Errorf("command %q already committed during setup", c.ID)
		}
	}
	prior := slices.Clone(before.Commits)
	win, err := a.compete(before.Revision, pair, first)
	if err != nil {
		return err
	}
	winner, loser := pair[win], pair[1-win]
	commits := append(prior, winner.ID)
	current, err := a.checkWrites(winner.After, commits, before.Revision, true)
	if err != nil {
		return fmt.Errorf("after %q won: %w", winner.ID, err)
	}
	if err := a.retryOld(winner, loser, commits, before.Revision, current); err != nil {
		return err
	}
	refreshed, err := a.checkWrites(winner.After, commits, current, false)
	if err != nil {
		return fmt.Errorf("old revision retry: %w", err)
	}
	retry := loser.Retry
	if err := a.expect(loser, refreshed, RevisionReply{Handled: retry.Handled, Reply: retry.Reply}); err != nil {
		return fmt.Errorf("refreshed retry: %w", err)
	}
	if retry.Committed {
		commits = append(commits, loser.ID)
	}
	if _, err := a.checkWrites(retry.After, commits, refreshed, retry.Committed); err != nil {
		return fmt.Errorf("refreshed retry: %w", err)
	}
	return nil
}

func (a RevisionAdapter[R]) retryOld(winner, loser RevisionCommand, commits []string, old, current R) error {
	if err := a.Restart(); err != nil {
		return fmt.Errorf("restart: %w", err)
	}
	if _, err := a.checkWrites(winner.After, commits, current, false); err != nil {
		return fmt.Errorf("after restart: %w", err)
	}
	want := RevisionReply{Handled: true, Reply: winner.Reply}
	if a.Policy == RevisionFirst {
		want = RevisionReply{Stale: true}
	}
	if err := a.expect(winner, old, want); err != nil {
		return fmt.Errorf("old revision retry: %w", err)
	}
	if _, err := a.checkWrites(winner.After, commits, current, false); err != nil {
		return fmt.Errorf("old revision retry: %w", err)
	}
	if err := a.expect(loser, old, RevisionReply{Stale: true}); err != nil {
		return fmt.Errorf("old revision retry: %w", err)
	}
	return nil
}

func (a RevisionAdapter[R]) expect(c RevisionCommand, rev R, want RevisionReply) error {
	got, err := a.Send(c.ID, c.Event, rev)
	if err != nil {
		return fmt.Errorf("%q: %w", c.ID, err)
	}
	if got != want {
		return fmt.Errorf("%q: got %+v, want %+v", c.ID, got, want)
	}
	return nil
}

func (a RevisionAdapter[R]) checkWrites(want Observation, ids []string, previous R, changed bool) (R, error) {
	got, err := a.Observe()
	if err != nil {
		return previous, fmt.Errorf("observe: %w", err)
	}
	if got.State != want.State || !slices.Equal(got.Actions, want.Actions) || !slices.Equal(got.Commits, ids) {
		return previous, fmt.Errorf("got %+v commits %q, want %+v commits %q", got.Observation, got.Commits, want, ids)
	}
	if (got.Revision != previous) != changed {
		return previous, fmt.Errorf("expected revision change=%t", changed)
	}
	return got.Revision, nil
}

// For the two ordered runs, hold the other caller until the first returns.
// In the unforced run both callers leave the start gate together.
func (a RevisionAdapter[R]) compete(rev R, pair [2]RevisionCommand, first int) (int, error) {
	var replies [2]RevisionReply
	var failures [2]error
	var wg sync.WaitGroup
	start, done := make(chan struct{}), make(chan struct{})
	for i, c := range pair {
		wg.Go(func() {
			<-start
			if first < len(pair) && i != first {
				<-done
			}
			replies[i], failures[i] = a.Send(c.ID, c.Event, rev)
			if i == first {
				close(done)
			}
		})
	}
	close(start)
	wg.Wait()
	for i, err := range failures {
		if err != nil {
			return 0, fmt.Errorf("command %q: %w", pair[i].ID, err)
		}
	}
	for i, c := range pair {
		if first < len(pair) && first != i {
			continue
		}
		if replies[i] == (RevisionReply{Handled: true, Reply: c.Reply}) && replies[1-i] == (RevisionReply{Stale: true}) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("expected one winner and one stale revision, got %q %+v, %q %+v", pair[0].ID, replies[0], pair[1].ID, replies[1])
}
