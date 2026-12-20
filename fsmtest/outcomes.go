package fsmtest

import (
	"fmt"
	"testing"
)

// OutcomeSpec holds a complete, validated export with symbolic results.
// It is separate from Spec so callers cannot accidentally skip result checks.
type OutcomeSpec struct{ spec *Spec }

// TestedCommands is the number of decisions exercised after the setup
// prefix in each case. Consumers can require a particular export mode.
func (s *OutcomeSpec) TestedCommands() int { return s.spec.commands }

// ParseOutcomes requires the original checked v4 export and the consumer's
// expected event alphabet. Refusals carry an explicit empty result.
func ParseOutcomes(data []byte, machine, initial string, events ...string) (*OutcomeSpec, error) {
	spec, err := parseFlat(data, machine, initial, events, true)
	if err != nil {
		return nil, err
	}
	return &OutcomeSpec{spec}, nil
}

// OutcomeAdapter connects a fresh handler with a cumulative action log,
// including startup actions. Report business replies separately from errors.
type OutcomeAdapter struct {
	Send    func(id, event string) (handled bool, result string, err error)
	Observe func() (Observation, error)
}

func (o *OutcomeSpec) replay(h OutcomeAdapter, trace []row) error {
	if h.Send == nil {
		return fmt.Errorf("fsmtest: missing outcome callback")
	}
	i := 0
	adapter := Adapter{Observe: h.Observe, Send: func(id, event string) (bool, error) {
		want := trace[i]
		i++
		handled, result, err := h.Send(id, event)
		if err != nil {
			return false, err
		}
		if result != *want.Result {
			return false, fmt.Errorf("result=%q, want %q", result, *want.Result)
		}
		return handled, nil
	}}
	return o.spec.replay(adapter, trace, "", false)
}

// ReplayOutcomes checks all cases, including setup and intermediate results,
// and returns the first mismatch. Each case starts with a fresh handler.
func ReplayOutcomes(spec *OutcomeSpec, newHandler func() OutcomeAdapter) error {
	if spec == nil || spec.spec == nil || newHandler == nil {
		return fmt.Errorf("fsmtest: missing outcome suite or handler factory")
	}
	for i, trace := range spec.spec.traces {
		if err := spec.replay(newHandler(), trace); err != nil {
			return fmt.Errorf("case %d: %w", i+1, err)
		}
	}
	return nil
}

// CheckOutcomes runs one subtest per case in the outcome export.
func CheckOutcomes(t *testing.T, spec *OutcomeSpec, newHandler func(*testing.T) OutcomeAdapter) {
	t.Helper()
	if spec == nil || spec.spec == nil || newHandler == nil {
		t.Fatal("fsmtest: missing outcome suite or handler factory")
	}
	for i, trace := range spec.spec.traces {
		t.Run(fmt.Sprintf("outcome/case-%d", i+1), func(t *testing.T) {
			if err := spec.replay(newHandler(t), trace); err != nil {
				t.Fatal(err)
			}
		})
	}
}
