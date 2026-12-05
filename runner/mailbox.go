package runner

import (
	"slices"
	"sync"
)

// Receipt belongs to one admitted command. Its result stays available after
// later commands have been processed.
type Receipt[S, A any] struct {
	sequence uint64
	done     chan struct{}
	state    S
	actions  []A
	err      error
}

// Sequence is the command's admission number in this mailbox, starting at one.
func (r *Receipt[S, A]) Sequence() uint64 { return r.sequence }

// Wait returns the state published for this command, its actions and any save
// error. Multiple callers can wait on the same receipt. Each gets its own slice.
func (r *Receipt[S, A]) Wait() (S, []A, error) {
	<-r.done
	return r.state, slices.Clone(r.actions), r.err
}

type command[S, E, A any] struct {
	event   E
	receipt *Receipt[S, A]
	next    *command[S, E, A]
}

// Mailbox serializes concurrent submissions in admission order. A single
// worker drains the in-memory queue and exits when it is empty. Reference data
// inside states, events and action elements must stay immutable while shared.
type Mailbox[S, E, A any] struct {
	mu       sync.Mutex
	state    S
	worker   *Runner[S, E, A]
	sequence uint64
	tail     *command[S, E, A]
}

// NewMailbox starts from an explicit initial or restored state. As with New,
// a nil save hook commits each proposed transition in memory. A step or save
// hook can submit more work but must return before that mailbox can process it.
func NewMailbox[S, E, A any](initial S, step func(S, E) (S, []A), save Save[S, E, A]) *Mailbox[S, E, A] {
	worker := New(initial, step, save)
	return &Mailbox[S, E, A]{worker: worker, state: worker.State()}
}

// State returns the last published state, including while a save is in progress.
func (m *Mailbox[S, E, A]) State() S {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Submit admits an event and returns its receipt without waiting for persistence.
// Concurrent calls are ordered when they append to the queue under its lock.
func (m *Mailbox[S, E, A]) Submit(event E) *Receipt[S, A] {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sequence++
	r := &Receipt[S, A]{sequence: m.sequence, done: make(chan struct{})}
	c := &command[S, E, A]{event: event, receipt: r}
	if m.tail == nil {
		go m.drain(c)
	} else {
		m.tail.next = c
	}
	m.tail = c
	return r
}

func (m *Mailbox[S, E, A]) drain(c *command[S, E, A]) {
	for c != nil {
		actions, err := m.worker.Dispatch(c.event)
		r := c.receipt
		r.state, r.err = m.worker.State(), err
		// A step may reuse its action buffer on the next dispatch.
		r.actions = slices.Clone(actions)

		m.mu.Lock()
		m.state = r.state
		close(r.done)
		c = c.next
		if c == nil {
			m.tail = nil
		}
		m.mu.Unlock()
	}
}
