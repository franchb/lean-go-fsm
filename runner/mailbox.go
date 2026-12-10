package runner

import (
	"errors"
	"slices"
	"sync"
)

// ErrClosed is returned for a command admitted after the mailbox committed a
// final state. That command was neither dispatched nor saved.
var ErrClosed = errors.New("runner: mailbox closed by a committed final state")

// Receipt belongs to one admitted command. Its result stays available after
// later commands have been processed.
type Receipt[S, A any] struct {
	sequence uint64
	done     chan struct{}
	state    S
	actions  []A
	err      error
	terminal bool
}

// Sequence is the command's admission number in this mailbox, starting at one.
func (r *Receipt[S, A]) Sequence() uint64 { return r.sequence }

// Wait returns the state published for this command, its actions and any save
// error. Multiple callers can wait on the same receipt. Each gets its own slice.
func (r *Receipt[S, A]) Wait() (S, []A, error) {
	<-r.done
	return r.state, slices.Clone(r.actions), r.err
}

// Terminal waits like Wait and reports whether the mailbox is closed after this
// command. It is true for the command whose save committed a final state and
// for every command admitted after it. Stop submitting once it returns true.
// It is always false for a mailbox created by NewMailbox.
func (r *Receipt[S, A]) Terminal() bool {
	<-r.done
	return r.terminal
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
	final    func(S) bool
	closed   bool
}

// NewMailbox starts from an explicit initial or restored state. As with New,
// a nil save hook commits each proposed transition in memory. A step or save
// hook can submit more work but must return before that mailbox can process it.
func NewMailbox[S, E, A any](initial S, step func(S, E) (S, []A), save Save[S, E, A]) *Mailbox[S, E, A] {
	worker := New(initial, step, save)
	return &Mailbox[S, E, A]{worker: worker, state: worker.State()}
}

// NewTerminalMailbox is NewMailbox with a declared set of final states. After a
// command's save succeeds and its next state is final, the mailbox closes. Each
// command admitted later receives the final state, no actions, ErrClosed and a
// terminal receipt, without calling step or save. A failed save leaves the
// mailbox open. A mailbox restored in a final state starts closed.
func NewTerminalMailbox[S, E, A any](initial S, step func(S, E) (S, []A), save Save[S, E, A], final func(S) bool) *Mailbox[S, E, A] {
	m := NewMailbox(initial, step, save)
	m.final, m.closed = final, final(initial)
	return m
}

// Closed reports whether a committed final state has closed the mailbox.
func (m *Mailbox[S, E, A]) Closed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed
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
	if m.closed && m.tail == nil {
		r.state, r.err, r.terminal = m.state, ErrClosed, true
		close(r.done)
		return r
	}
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
		r := c.receipt
		// Only this worker writes closed while the queue is non-empty.
		if m.closed {
			r.state, r.err, r.terminal = m.worker.State(), ErrClosed, true
		} else {
			actions, err := m.worker.Dispatch(c.event)
			r.state, r.err = m.worker.State(), err
			// A step may reuse its action buffer on the next dispatch.
			r.actions = slices.Clone(actions)
			r.terminal = err == nil && m.final != nil && m.final(r.state)
		}

		m.mu.Lock()
		m.state = r.state
		m.closed = m.closed || r.terminal
		close(r.done)
		c = c.next
		if c == nil {
			m.tail = nil
		}
		m.mu.Unlock()
	}
}
