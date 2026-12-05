package uploadhandler_test

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"example.org/fsm-consumer/uploadhandler"
)

type row struct {
	Class, Source, Target string
	Input                 json.RawMessage
	Enabled               bool
	Data                  uploadhandler.Data
	Effects               []uploadhandler.Effect
}

type suite struct {
	Schema, Machine string
	Initial         uploadhandler.Snapshot
	Cases           [][]row
}

//go:embed testdata/upload.json
var fixtures []byte

func loadSuite(t *testing.T) suite {
	t.Helper()
	var s suite
	if err := json.Unmarshal(fixtures, &s); err != nil {
		t.Fatal(err)
	}
	if s.Schema != "lean-go-fsm/typed-fixtures/v1" || s.Machine != "Upload" || len(s.Cases) == 0 {
		t.Fatal("expected typed upload fixtures")
	}
	return s
}

type handler interface {
	Handle([]byte) (bool, error)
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
			enabled, err := h.Handle(step.Input)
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
	if err := replay(loadSuite(t), func(deliver func(uploadhandler.Effect)) handler {
		return uploadhandler.New(deliver)
	}); err != nil {
		t.Fatal(err)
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
	s := loadSuite(t)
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
