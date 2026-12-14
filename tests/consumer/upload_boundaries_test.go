package consumer_test

import (
	"math"
	"testing"

	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

func TestUploadBoundaries(t *testing.T) {
	for _, attempt := range []uint64{1, 8, math.MaxUint64} {
		state, data, _ := m.StepEffects(m.Initial(), m.Data{}, m.InputBegin(42))
		state, data, _ = m.StepEffects(state, data, m.InputSent(attempt))
		for _, part := range fsmtest.BoundaryValues(data.Part) {
			for _, token := range fsmtest.BoundaryValues(data.Attempt) {
				want := m.RejectionReasonNone()
				switch {
				case part != 42:
					want = m.RejectionReasonWrongPart()
				case token < attempt:
					want = m.RejectionReasonStaleAck()
				case token > attempt:
					want = m.RejectionReasonFutureAck()
				}
				got := m.ExplainInput(state, data, m.InputAck(part, token))
				if got.Reason != want {
					t.Fatal(attempt, part, token, got.Reason, want)
				}
			}
		}
	}
}
