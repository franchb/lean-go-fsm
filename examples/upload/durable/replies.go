package durable

import (
	"encoding/json"
	"errors"
	"github.com/franchb/lean-go-fsm/examples/upload"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
	"github.com/franchb/lean-go-fsm/workflow"
)

// Command is the upload/v1 wire representation. Unused arguments must be zero.
type Command struct {
	Kind    string
	Part    uint32
	Attempt uint64
}

// Reply captures the attempt before dispatch, even when a command advances it.
type Reply struct {
	ExpectedAttempt uint64
	State           m.State
	Reason          string
}

func (c Command) input() (m.Input, error) {
	switch {
	case c.Kind == "begin" && c.Attempt == 0:
		return m.InputBegin(c.Part), nil
	case c.Kind == "sent" && c.Part == 0:
		return m.InputSent(c.Attempt), nil
	case c.Kind == "ack":
		return m.InputAck(c.Part, c.Attempt), nil
	case c.Kind == "timeout" && c.Part == 0:
		return m.InputTimeout(c.Attempt), nil
	case c.Kind == "pause" && c.Part == 0 && c.Attempt == 0:
		return m.InputPause(), nil
	case c.Kind == "resume" && c.Part == 0:
		return m.InputResume(c.Attempt), nil
	case c.Kind == "cancel" && c.Part == 0 && c.Attempt == 0:
		return m.InputCancel(), nil
	default:
		return m.Input{}, errors.New("invalid upload command")
	}
}

// Commands returns a portable handler. Timer actions are external intents.
func Commands() workflow.Contract[Command, Reply] {
	return workflow.Contract[Command, Reply]{Schema: "upload/v1",
		Validate: func(c Command) error { _, err := c.input(); return err }, Handle: handleCommand}
}

func handleCommand(raw []byte, c Command) (workflow.Result[Reply], error) {
	var result workflow.Result[Reply]
	var s upload.Session
	if err := json.Unmarshal(raw, &s); err != nil {
		return result, err
	}
	i, err := c.input()
	if err != nil {
		return result, err
	}
	d := m.ExplainInput(s.State, s.Data, i)
	code, err := reasonCode(d.Reason)
	if err != nil {
		return result, err
	}
	result.Accepted, result.Reason = d.Accepted(), code
	result.Reply = Reply{ExpectedAttempt: s.Data.Attempt, State: d.State, Reason: code}
	result.Snapshot, err = json.Marshal(upload.Session{State: d.State, Data: d.Data})
	if err != nil {
		return result, err
	}
	for _, e := range d.Effects {
		payload, err := json.Marshal(e.Payload)
		if err != nil {
			return result, err
		}
		result.Effects = append(result.Effects, workflow.Effect{Kind: e.Kind.String(), Payload: payload})
	}
	return result, nil
}
