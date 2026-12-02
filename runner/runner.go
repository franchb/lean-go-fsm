// Package runner drives extracted transitions from Go. This hand-written
// package, its hooks and their effects are outside the Lean proof boundary.
package runner

import "slices"

// Save persists a proposed transition before the runner commits it in memory.
// Implementations reporting an error must handle partial writes and retries.
type Save[S, E, A any] func(previous S, event E, next S, actions []A) error

// Runner holds the current state. Its owner serializes calls to State and Dispatch.
type Runner[S, E, A any] struct {
	state S
	step  func(S, E) (S, []A)
	save  Save[S, E, A]
}

// New starts from an explicit initial or restored state. A nil hook skips persistence.
func New[S, E, A any](initial S, step func(S, E) (S, []A), save Save[S, E, A]) *Runner[S, E, A] {
	return &Runner[S, E, A]{state: initial, step: step, save: save}
}

func (r *Runner[S, E, A]) State() S { return r.state }

// Dispatch consumes one event. On a save error, the previous state remains
// current and the caller receives no actions to execute.
func (r *Runner[S, E, A]) Dispatch(event E) ([]A, error) {
	next, actions := r.step(r.state, event)
	if r.save != nil {
		if err := r.save(r.state, event, next, slices.Clone(actions)); err != nil {
			return nil, err
		}
	}
	r.state = next
	return actions, nil
}
