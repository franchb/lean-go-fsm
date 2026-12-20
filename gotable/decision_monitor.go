package gotable

import "fmt"

// ObservedDecision records the reply delivered by the handler alongside
// the state and ordered effects. A disabled command has an empty result.
type ObservedDecision struct {
	Observation
	Result string `json:"result"`
}

func (m *Machine[S, E, A]) checkReply(s S, e E, result string) error {
	want := m.outcomes[key[S, E]{s, e}]
	if want != result {
		return fmt.Errorf("%w on %q: result %q, expected %q", ErrDiverged, e, result, want)
	}
	return nil
}

// ReplayDecisions checks an ordered stream, stopping before the first bad
// decision. A transport error must be resolved before reporting a decision.
func ReplayDecisions(m interface{ ObserveDecision(ObservedDecision) error }, stream []ObservedDecision) error {
	return replayStream(stream, m.ObserveDecision)
}

func replayStream[T any](stream []T, observe func(T) error) error {
	for i, d := range stream {
		if err := observe(d); err != nil {
			return fmt.Errorf("observation %d: %w", i, err)
		}
	}
	return nil
}
