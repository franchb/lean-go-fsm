package uploadhandler_test

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"example.org/fsm-consumer/uploadhandler"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

type row struct {
	Class, Source, Target, Reason string
	Input                         json.RawMessage
	Enabled                       bool
	Data                          uploadhandler.Data
	Effects                       []uploadhandler.Effect
}

type suite struct {
	Schema, Machine string
	Initial         uploadhandler.Snapshot
	Cases           [][]row
}

//go:embed testdata/upload.json
var fixtures []byte

//go:embed testdata/upload-reasons.json
var reasonFixtures []byte

const typedV1 = "lean-go-fsm/typed-fixtures/v1"
const typedV2 = "lean-go-fsm/typed-fixtures/v2"

func loadSuite(t *testing.T, data []byte, schema string) suite {
	t.Helper()
	var s suite
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	if s.Schema != schema || s.Machine != "Upload" || len(s.Cases) == 0 {
		t.Fatalf("expected %s upload fixtures", schema)
	}
	return s
}

type handler interface {
	Handle([]byte) (bool, error)
	HandleExplained([]byte) (m.InputExplanation, error)
	Snapshot() uploadhandler.Snapshot
}

type factory func(func(uploadhandler.Effect)) handler

func replay(s suite, makeHandler factory) error {
	for n, trace := range s.Cases {
		var delivered []uploadhandler.Effect
		h := makeHandler(func(e uploadhandler.Effect) { delivered = append(delivered, e) })
		if got := h.Snapshot(); got != s.Initial {
			return fmt.Errorf("case %d starts at %v, want %v", n, got, s.Initial)
		}
		for i, step := range trace {
			if before := h.Snapshot(); before.State != step.Source {
				return fmt.Errorf("case %d step %d starts at %s, want %s", n, i, before.State, step.Source)
			}
			delivered = nil
			var enabled bool
			var err error
			if s.Schema == typedV2 {
				var report m.InputExplanation
				report, err = h.HandleExplained(step.Input)
				enabled = report.Accepted()
				if err == nil && report.Reason.String() != step.Reason {
					return fmt.Errorf("%s input %s: reason %s, want %s", step.Class, step.Input, report.Reason, step.Reason)
				}
			} else {
				enabled, err = h.Handle(step.Input)
			}
			got := h.Snapshot()
			if err != nil || enabled != step.Enabled || got.State != step.Target ||
				got.Data != step.Data || !slices.Equal(delivered, step.Effects) {
				return fmt.Errorf("%s input %s: enabled=%v snapshot=%v effects=%v err=%v, want %v %s %v %v",
					step.Class, step.Input, enabled, got, delivered, err, step.Enabled, step.Target, step.Data, step.Effects)
			}
		}
	}
	return nil
}

func TestTypedUploadConformance(t *testing.T) {
	for _, tc := range []struct {
		schema string
		data   []byte
	}{{typedV1, fixtures}, {typedV2, reasonFixtures}} {
		t.Run(tc.schema, func(t *testing.T) {
			if err := replay(loadSuite(t, tc.data, tc.schema), func(deliver func(uploadhandler.Effect)) handler {
				return uploadhandler.New(deliver)
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// This broken adapter replaces the caller's acknowledgement token with the current token.
type usesCurrentAttempt struct{ *uploadhandler.Handler }

func (h usesCurrentAttempt) Handle(b []byte) (bool, error) {
	var req struct {
		Command string
		Part    uint32
	}
	if err := json.Unmarshal(b, &req); err != nil {
		return false, err
	}
	if req.Command == "Ack" {
		b = fmt.Appendf(nil, `{"command":"Ack","part":%d,"attempt":"%d"}`, req.Part, h.Snapshot().Data.Attempt)
	}
	return h.Handler.Handle(b)
}

func TestTypedFixturesDetectHandlerErrors(t *testing.T) {
	s := loadSuite(t, fixtures, typedV1)
	for _, tc := range []struct {
		class string
		make  factory
	}{
		{"staleAck", func(deliver func(uploadhandler.Effect)) handler {
			return usesCurrentAttempt{uploadhandler.New(deliver)}
		}},
		{"matchingAck", func(deliver func(uploadhandler.Effect)) handler {
			return uploadhandler.New(func(e uploadhandler.Effect) {
				if e.Kind == "CancelTimer" && e.Payload.Attempt == 8 {
					e.Payload.Attempt = 7
				}
				deliver(e)
			})
		}},
	} {
		t.Run(tc.class, func(t *testing.T) {
			err := replay(s, tc.make)
			if err == nil || !strings.HasPrefix(err.Error(), "Upload.Fixtures.Class."+tc.class+" ") {
				t.Fatalf("expected a fixture mismatch for %s, got %v", tc.class, err)
			}
			t.Log(err)
		})
	}
}

// This adapter changes only the rejection code returned to the caller.
type swappedAckReasons struct{ *uploadhandler.Handler }

func (h swappedAckReasons) HandleExplained(b []byte) (m.InputExplanation, error) {
	report, err := h.Handler.HandleExplained(b)
	switch report.Reason {
	case m.RejectionReasonStaleAck():
		report.Reason = m.RejectionReasonFutureAck()
	case m.RejectionReasonFutureAck():
		report.Reason = m.RejectionReasonStaleAck()
	}
	return report, err
}

func TestTypedFixturesDetectSwappedReasons(t *testing.T) {
	err := replay(loadSuite(t, reasonFixtures, typedV2), func(deliver func(uploadhandler.Effect)) handler {
		return swappedAckReasons{uploadhandler.New(deliver)}
	})
	if err == nil || !strings.Contains(err.Error(), "reason Upload.RejectionReason.FutureAck, want Upload.RejectionReason.StaleAck") {
		t.Fatalf("expected a reason mismatch for the stale acknowledgement, got %v", err)
	}
}
