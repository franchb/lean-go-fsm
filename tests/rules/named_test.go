package policy_test

import (
	"errors"
	a "example.org/policy/named"
	m "example.org/policy/parts"
	"slices"
	"testing"
)

func TestNamedInputs(t *testing.T) {
	codes := []m.Event{m.EventAckV1V1(), m.EventAckV1V2(), m.EventAckV2V1(), m.EventAckV2V2(), m.EventRetryV2V2()}
	inputs := []a.Input{a.Ack{Part: 1, Attempt: 1}, a.Ack{Part: 1, Attempt: 2}, a.Ack{Part: 2, Attempt: 1}, a.Ack{Part: 2, Attempt: 2}, a.Retry{Part: 2, Attempt: 2}}
	for j, input := range inputs {
		code, err := a.Encode(input)
		if err != nil || code != codes[j] {
			t.Fatal(input, err)
		}
		decoded, err := a.Decode(code)
		if err != nil || decoded != input {
			t.Fatal(decoded, err)
		}
		for i, s := range []m.State{m.StateWaitingV1V1(), m.StateWaitingV2V2()} {
			label, data, err := a.Inspect(s)
			if err != nil || label != "waiting" || data.Part != uint16(i+1) || data.Attempt != uint16(i+1) {
				t.Fatal(label, data, err)
			}
			dst, actions, ok, err := a.Dispatch(s, input)
			want, log := m.Step(s, code)
			if err != nil || ok != m.Enabled(s, code) || dst != want || !slices.Equal(log, actions) {
				t.Fatal(input, err)
			}
		}
	}
	for _, bad := range []a.Input{nil, a.Ack{Part: 3, Attempt: 1}, a.Retry{Part: 1, Attempt: 2}} {
		next, actions, ok, err := a.Dispatch(m.Initial(), bad)
		if ok || next != m.Initial() || len(actions) > 0 || !errors.Is(err, a.ErrDomain) {
			t.Fatal(bad, err)
		}
	}
}
