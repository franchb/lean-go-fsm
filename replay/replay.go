// Package replay compares concrete typed-input traces across versions of a Go machine.
package replay

import (
	"bytes"
	"fmt"
	"slices"
)

// Adapter replays ordered action IDs. EffectAdapter also compares captured arguments.
type Adapter[I, S, D any] = EffectAdapter[I, S, D, string]

// EffectAdapter connects a version's generated operations to the common input I and
// application data view D. S contains that version's control state and data.
// Restore may migrate its private snapshot copy. View and StepInput use stable,
// normalized state IDs and effect values. Keep all effects in emission order.
// Inputs are read-only. Each restored session owns its data independently.
type EffectAdapter[I, S, D, F any] struct {
	Restore      func(snapshot []byte) (S, error)
	EnabledInput func(S, I) bool
	StepInput    func(S, I) (S, []F)
	View         func(S) (state string, data D)
}

// Observation is the result of dispatch with action IDs.
type Observation[D any] = EffectObservation[D, string]

// EffectObservation combines availability before dispatch with the result after dispatch.
type EffectObservation[D, F any] struct {
	Enabled bool
	State   string
	Data    D
	Actions []F
}

// Difference reports a divergence when replaying action IDs.
type Difference[I, D any] = EffectDifference[I, D, string]

// EffectDifference records the first differing input, its zero-based index and both observations.
type EffectDifference[I, D, F any] struct {
	Index int
	Input I
	Old   EffectObservation[D, F]
	New   EffectObservation[D, F]
}

func (a EffectAdapter[I, S, D, F]) step(s S, input I) (S, EffectObservation[D, F]) {
	enabled := a.EnabledInput(s, input)
	next, actions := a.StepInput(s, input)
	state, data := a.View(next)
	return next, EffectObservation[D, F]{Enabled: enabled, State: state, Data: data, Actions: actions}
}

// Compare restores both versions and replays inputs in order. Both total steps
// run even for a disabled input. equalData defines equality for normalized data.
// A restore failure or different starting views gives an error. (nil, nil)
// means all supplied observations agree, including for an empty input list.
func Compare[I, S, T, D any](snapshot []byte, inputs []I, old Adapter[I, S, D], next Adapter[I, T, D], equalData func(D, D) bool) (*Difference[I, D], error) {
	return CompareEffects(snapshot, inputs, old, next, equalData, func(a, b string) bool { return a == b })
}

// CompareEffects replays the same inputs and compares effects in emission order.
// equalEffect should compare both the action kind and its captured arguments.
// Restore errors, starting views and a successful replay have the same semantics as Compare.
func CompareEffects[I, S, T, D, F any](
	snapshot []byte, inputs []I,
	old EffectAdapter[I, S, D, F], next EffectAdapter[I, T, D, F],
	equalData func(D, D) bool, equalEffect func(F, F) bool,
) (*EffectDifference[I, D, F], error) {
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
		var oldResult, newResult EffectObservation[D, F]
		left, oldResult = old.step(left, input)
		right, newResult = next.step(right, input)
		if oldResult.Enabled != newResult.Enabled || oldResult.State != newResult.State ||
			!equalData(oldResult.Data, newResult.Data) || !slices.EqualFunc(oldResult.Actions, newResult.Actions, equalEffect) {
			return &EffectDifference[I, D, F]{Index: index, Input: input, Old: oldResult, New: newResult}, nil
		}
	}
	return nil, nil
}
