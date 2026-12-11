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
type EffectDifference[I, D, F any] TraceDifference[I, EffectObservation[D, F]]

// TraceDifference contains the first pair of unequal per-input observations.
type TraceDifference[I, O any] struct {
	Index    int
	Input    I
	Old, New O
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
	diff, err := compareTrace(snapshot, inputs,
		traceVersion[I, S, D, EffectObservation[D, F]]{old.Restore, old.View, old.step},
		traceVersion[I, T, D, EffectObservation[D, F]]{next.Restore, next.View, next.step},
		equalData, func(a, b EffectObservation[D, F]) bool { return equalObservation(a, b, equalData, equalEffect) })
	return (*EffectDifference[I, D, F])(diff), err
}

func equalObservation[D, F any](a, b EffectObservation[D, F], equalData func(D, D) bool, equalEffect func(F, F) bool) bool {
	return a.Enabled == b.Enabled && a.State == b.State && equalData(a.Data, b.Data) &&
		slices.EqualFunc(a.Actions, b.Actions, equalEffect)
}

// ExplainedObservation includes the stable public reason ID supplied by an adapter.
type ExplainedObservation[D, F any] struct {
	EffectObservation[D, F]
	Reason string
}

// Decision contains the application-visible outputs of one explained dispatch.
type Decision[F any] struct {
	Enabled bool
	Reason  string
	Effects []F
}

// ExplainedAdapter normalizes one generated ExplainInput result, including its
// version-specific reason constructor, into an application-defined public reason ID.
type ExplainedAdapter[I, S, D, F any] struct {
	Restore      func([]byte) (S, error)
	View         func(S) (string, D)
	ExplainInput func(S, I) (S, Decision[F])
}

func (a ExplainedAdapter[I, S, D, F]) step(s S, i I) (S, ExplainedObservation[D, F]) {
	next, decision := a.ExplainInput(s, i)
	state, data := a.View(next)
	observation := EffectObservation[D, F]{Enabled: decision.Enabled, State: state, Data: data, Actions: decision.Effects}
	return next, ExplainedObservation[D, F]{EffectObservation: observation, Reason: decision.Reason}
}

// CompareExplained compares the public reason in addition to availability, resulting
// state, data and ordered effects. Index zero is the first input after restore.
func CompareExplained[I, S, T, D, F any](snapshot []byte, inputs []I,
	old ExplainedAdapter[I, S, D, F], next ExplainedAdapter[I, T, D, F],
	equalData func(D, D) bool, equalEffect func(F, F) bool,
) (*TraceDifference[I, ExplainedObservation[D, F]], error) {
	return compareTrace(snapshot, inputs,
		traceVersion[I, S, D, ExplainedObservation[D, F]]{old.Restore, old.View, old.step},
		traceVersion[I, T, D, ExplainedObservation[D, F]]{next.Restore, next.View, next.step},
		equalData, func(a, b ExplainedObservation[D, F]) bool {
			return a.Reason == b.Reason && equalObservation(a.EffectObservation, b.EffectObservation, equalData, equalEffect)
		})
}

type traceVersion[I, S, D, O any] struct {
	restore func([]byte) (S, error)
	view    func(S) (string, D)
	step    func(S, I) (S, O)
}

func compareTrace[I, S, T, D, O any](snapshot []byte, inputs []I,
	old traceVersion[I, S, D, O], next traceVersion[I, T, D, O],
	equalData func(D, D) bool, equalObservation func(O, O) bool,
) (*TraceDifference[I, O], error) {
	left, err := old.restore(bytes.Clone(snapshot))
	if err != nil {
		return nil, fmt.Errorf("restore old version: %w", err)
	}
	right, err := next.restore(bytes.Clone(snapshot))
	if err != nil {
		return nil, fmt.Errorf("restore new version: %w", err)
	}
	oldState, oldData := old.view(left)
	newState, newData := next.view(right)
	if oldState != newState || !equalData(oldData, newData) {
		return nil, fmt.Errorf("replay: restored state or data differs (old state %q, new state %q)", oldState, newState)
	}
	for index, input := range inputs {
		var oldResult, newResult O
		left, oldResult = old.step(left, input)
		right, newResult = next.step(right, input)
		if !equalObservation(oldResult, newResult) {
			return &TraceDifference[I, O]{Index: index, Input: input, Old: oldResult, New: newResult}, nil
		}
	}
	return nil, nil
}
