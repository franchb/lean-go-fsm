// Package replay compares concrete typed-input traces across versions of a Go machine.
package replay

import (
	"bytes"
	"fmt"
	"slices"
)

// Adapter connects a version's generated operations to the common input I and
// application data view D. S contains that version's control state and data.
// Restore may migrate its private snapshot copy. View and StepInput use stable,
// comparable-by-name state and action IDs. Keep all action IDs in emission order.
// Inputs are read-only. Each restored session owns its data independently.
type Adapter[I, S, D any] struct {
	Restore      func(snapshot []byte) (S, error)
	EnabledInput func(S, I) bool
	StepInput    func(S, I) (S, []string)
	View         func(S) (state string, data D)
}

// Observation combines availability before dispatch with the result after dispatch.
type Observation[D any] struct {
	Enabled bool
	State   string
	Data    D
	Actions []string
}

// Difference records the first differing input, its zero-based index and both observations.
type Difference[I, D any] struct {
	Index int
	Input I
	Old   Observation[D]
	New   Observation[D]
}

func (a Adapter[I, S, D]) step(s S, input I) (S, Observation[D]) {
	enabled := a.EnabledInput(s, input)
	next, actions := a.StepInput(s, input)
	state, data := a.View(next)
	return next, Observation[D]{Enabled: enabled, State: state, Data: data, Actions: actions}
}

// Compare restores both versions and replays inputs in order. Both total steps
// run even for a disabled input. equalData defines equality for normalized data.
// A restore failure or different starting views gives an error. (nil, nil)
// means all supplied observations agree, including for an empty input list.
func Compare[I, S, T, D any](snapshot []byte, inputs []I, old Adapter[I, S, D], next Adapter[I, T, D], equalData func(D, D) bool) (*Difference[I, D], error) {
	left, err := old.Restore(bytes.Clone(snapshot))
	if err != nil {
		return nil, fmt.Errorf("restore old version: %w", err)
	}
	right, err := next.Restore(bytes.Clone(snapshot))
	if err != nil {
		return nil, fmt.Errorf("restore new version: %w", err)
	}
	oldState, oldData := old.View(left)
	newState, newData := next.View(right)
	if oldState != newState || !equalData(oldData, newData) {
		return nil, fmt.Errorf("replay: restored state or data differs (old state %q, new state %q)", oldState, newState)
	}
	for index, input := range inputs {
		var oldResult, newResult Observation[D]
		left, oldResult = old.step(left, input)
		right, newResult = next.step(right, input)
		if oldResult.Enabled != newResult.Enabled || oldResult.State != newResult.State ||
			!equalData(oldResult.Data, newResult.Data) || !slices.Equal(oldResult.Actions, newResult.Actions) {
			return &Difference[I, D]{Index: index, Input: input, Old: oldResult, New: newResult}, nil
		}
	}
	return nil, nil
}
