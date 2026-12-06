package uploadhandler_test

import (
	"slices"
	"strings"
	"testing"

	"example.org/fsm-consumer/uploadhandler"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func TestExplainInputThroughUploadHandler(t *testing.T) {
	none := m.RejectionReasonNone()
	steps := []struct {
		body   string
		input  m.Input
		reason m.RejectionReason
	}{
		{`{"command":"Begin","part":42}`, m.InputBegin(42), none},
		{`{"command":"Sent","attempt":"0"}`, m.InputSent(0), m.RejectionReasonNonfreshSent()},
		{`{"command":"Sent","attempt":"7"}`, m.InputSent(7), none},
		{`{"command":"Pause"}`, m.InputPause(), none},
		{`{"command":"Resume","attempt":"7"}`, m.InputResume(7), m.RejectionReasonNonfreshResume()},
		{`{"command":"Resume","attempt":"8"}`, m.InputResume(8), none},
		{`{"command":"Timeout","attempt":"7"}`, m.InputTimeout(7), m.RejectionReasonWrongTimeout()},
		{`{"command":"Ack","part":42,"attempt":"7"}`, m.InputAck(42, 7), m.RejectionReasonStaleAck()},
		{`{"command":"Ack","part":42,"attempt":"9"}`, m.InputAck(42, 9), m.RejectionReasonFutureAck()},
		{`{"command":"Ack","part":41,"attempt":"7"}`, m.InputAck(41, 7), m.RejectionReasonWrongPart()},
		{`{"command":"Ack","part":42,"attempt":"8"}`, m.InputAck(42, 8), none},
		{`{"command":"Ack","part":42,"attempt":"8"}`, m.InputAck(42, 8), m.RejectionReasonUnavailable()},
		{`{"command":"Ack","part":41,"attempt":"7"}`, m.InputAck(41, 7), m.RejectionReasonUnavailable()},
	}
	var delivered []uploadhandler.Effect
	h := uploadhandler.New(func(e uploadhandler.Effect) { delivered = append(delivered, e) })
	state, data := m.Initial(), m.Data{}
	for _, tc := range steps {
		delivered = nil
		enabled := m.EnabledInput(state, data, tc.input)
		next, after, effects := m.StepEffects(state, data, tc.input)
		report, err := h.HandleExplained([]byte(tc.body))
		if err != nil {
			t.Fatalf("%s: %v", tc.body, err)
		}
		if report.Reason != tc.reason || report.Accepted() != (tc.reason == none) {
			t.Fatalf("%s: reason %s, accepted %t; want %s, %t", tc.body, report.Reason, report.Accepted(), tc.reason, tc.reason == none)
		}
		if report.Accepted() != enabled {
			t.Fatalf("%s: Accepted() = %t, EnabledInput() = %t", tc.body, report.Accepted(), enabled)
		}
		wantSnapshot := uploadhandler.Snapshot{State: next.String(), Data: uploadhandler.Data(after)}
		if report.State != next || report.Data != after || !slices.Equal(report.Effects, effects) || h.Snapshot() != wantSnapshot {
			t.Fatalf("%s: report %+v, want snapshot %+v and effects %v", tc.body, report, wantSnapshot, effects)
		}
		if !slices.EqualFunc(delivered, effects, func(got uploadhandler.Effect, want m.Effect) bool {
			return got.Kind == strings.TrimPrefix(want.Kind.String(), "Upload.Action.") && got.Payload == uploadhandler.Data(want.Payload)
		}) {
			t.Fatalf("%s: delivered %v, want %v", tc.body, delivered, effects)
		}
		if tc.input.IsAck() && tc.reason == none {
			payload := uploadhandler.Data{Part: 42, Attempt: 8}
			want := []uploadhandler.Effect{{Kind: "CancelTimer", Payload: payload}, {Kind: "Commit", Payload: payload}}
			if !slices.Equal(delivered, want) {
				t.Fatalf("%s: delivered %v, want %v", tc.body, delivered, want)
			}
		} else if slices.ContainsFunc(delivered, func(e uploadhandler.Effect) bool { return e.Kind == "Commit" }) {
			t.Fatalf("%s unexpectedly committed", tc.body)
		}
		state, data = next, after
	}
}
