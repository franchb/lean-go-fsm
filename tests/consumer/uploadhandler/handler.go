// Package uploadhandler accepts JSON commands for one serially driven upload.
package uploadhandler

import (
	"encoding/json"
	"fmt"
	"strings"

	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

type Data struct {
	Part    uint32 `json:"part"`
	Attempt uint64 `json:"attempt,string"`
}

type Effect struct {
	Kind    string
	Payload Data
}

type Snapshot struct {
	State string
	Data  Data
}

type Handler struct {
	state   m.State
	data    m.Data
	deliver func(Effect)
}

func New(deliver func(Effect)) *Handler {
	return &Handler{state: m.Initial(), deliver: deliver}
}

func (h *Handler) Snapshot() Snapshot {
	return Snapshot{h.state.String(), Data(h.data)}
}

type request struct {
	Command string
	Part    *uint32
	Attempt *uint64 `json:"attempt,string"`
}

func (r request) input() (m.Input, error) {
	switch {
	case r.Command == "Begin" && r.Part != nil:
		return m.InputBegin(*r.Part), nil
	case r.Command == "Sent" && r.Attempt != nil:
		return m.InputSent(*r.Attempt), nil
	case r.Command == "Ack" && r.Part != nil && r.Attempt != nil:
		return m.InputAck(*r.Part, *r.Attempt), nil
	case r.Command == "Timeout" && r.Attempt != nil:
		return m.InputTimeout(*r.Attempt), nil
	case r.Command == "Resume" && r.Attempt != nil:
		return m.InputResume(*r.Attempt), nil
	case r.Command == "Pause":
		return m.InputPause(), nil
	case r.Command == "Cancel":
		return m.InputCancel(), nil
	}
	return m.Input{}, fmt.Errorf("invalid upload request %q", r.Command)
}

// Handle reports whether the command was accepted and delivers its effects in order.
func (h *Handler) Handle(body []byte) (bool, error) {
	report, err := h.HandleExplained(body)
	return err == nil && report.Accepted(), err
}

// HandleExplained returns the model's decision after processing one JSON command.
func (h *Handler) HandleExplained(body []byte) (m.InputExplanation, error) {
	var r request
	if err := json.Unmarshal(body, &r); err != nil {
		return m.InputExplanation{}, err
	}
	input, err := r.input()
	if err != nil {
		return m.InputExplanation{}, err
	}
	report := m.ExplainInput(h.state, h.data, input)
	h.state, h.data = report.State, report.Data
	for _, effect := range report.Effects {
		h.deliver(Effect{strings.TrimPrefix(effect.Kind.String(), "Upload.Action."), Data(effect.Payload)})
	}
	return report, nil
}
