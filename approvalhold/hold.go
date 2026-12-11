// Package approvalhold keeps a proposed Go command until an external decision
// arrives. Serialize operations for each hold and persist the hold, workflow
// state, and resulting effects in the same transaction.
package approvalhold

import (
	"encoding/json"
	"errors"

	model "github.com/franchb/lean-go-fsm/approvalhold/machine"
)

// Token identifies one pending decision. Give each independently persisted hold
// a stable, unique owner ID, including across different workflow types.
type Token struct {
	Owner   uint64 `json:"owner"`
	Attempt uint64 `json:"attempt"`
}

func (t *Token) UnmarshalJSON(b []byte) error {
	var v struct {
		Owner   *uint64 `json:"owner"`
		Attempt *uint64 `json:"attempt"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if v.Owner == nil || v.Attempt == nil || *v.Attempt == 0 {
		return errors.New("approvalhold: decision requires an owner and an issued attempt")
	}
	*t = Token{*v.Owner, *v.Attempt}
	return nil
}

var (
	ErrBusy      = errors.New("approvalhold: another decision is pending")
	ErrExhausted = errors.New("approvalhold: attempt counter exhausted")
)

// Hold stores the proposed command while the workflow remains at its source.
// Treat commands as immutable and choose a JSON representation that round-trips.
type Hold[C any] struct {
	state   model.State
	data    model.Data
	command C
}

// New starts a previously unused owner. Restore saved owners to retain issued attempts.
func New[C any](owner uint64) Hold[C] {
	return Hold[C]{state: model.Initial(), data: model.Data{Owner: owner}}
}

// Pending returns the token to send or recover with an approval request.
func (h Hold[C]) Pending() (Token, bool) {
	if h.state != model.StatePending() {
		return Token{}, false
	}
	return Token{h.data.Owner, h.data.Attempt}, true
}

// Prepare holds command and issues a fresh token. Failure preserves the prior hold.
func (h Hold[C]) Prepare(command C) (Hold[C], Token, error) {
	state, data, actions := model.StepInput(h.state, h.data, model.InputPrepare())
	switch actions[0] {
	case model.ActionBusy():
		return h, Token{}, ErrBusy
	case model.ActionExhausted():
		return h, Token{}, ErrExhausted
	default: // Requested
		return Hold[C]{state, data, command}, Token{data.Owner, data.Attempt}, nil
	}
}

// Approve releases the saved command once for its matching token.
func (h Hold[C]) Approve(t Token) (Hold[C], C, bool) {
	return h.resolve(model.InputApprove(t.Owner, t.Attempt))
}

// Cancel discards the held command for its matching token.
func (h Hold[C]) Cancel(t Token) (Hold[C], bool) {
	next, _, ok := h.resolve(model.InputCancel(t.Owner, t.Attempt))
	return next, ok
}

func (h Hold[C]) resolve(input model.Input) (Hold[C], C, bool) {
	state, data, actions := model.StepInput(h.state, h.data, input)
	if len(actions) == 0 {
		var zero C
		return h, zero, false
	}
	return Hold[C]{state: state, data: data}, h.command, true
}

type saved struct {
	Phase   *model.State    `json:"phase"`
	Owner   *uint64         `json:"owner"`
	Attempt *uint64         `json:"attempt"`
	Command json.RawMessage `json:"command,omitempty"`
}

func (h Hold[C]) MarshalJSON() ([]byte, error) {
	v := saved{Phase: &h.state, Owner: &h.data.Owner, Attempt: &h.data.Attempt}
	if _, pending := h.Pending(); pending {
		command, err := json.Marshal(h.command)
		if err != nil {
			return nil, err
		}
		v.Command = command
	}
	return json.Marshal(v)
}

func (h *Hold[C]) UnmarshalJSON(b []byte) error {
	var v saved
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if v.Phase == nil || v.Owner == nil || v.Attempt == nil {
		return errors.New("approvalhold: incomplete snapshot")
	}
	next := Hold[C]{state: *v.Phase, data: model.Data{Owner: *v.Owner, Attempt: *v.Attempt}}
	if _, pending := next.Pending(); pending {
		if *v.Attempt == 0 || len(v.Command) == 0 {
			return errors.New("approvalhold: pending snapshot requires an issued attempt and command")
		}
		if err := json.Unmarshal(v.Command, &next.command); err != nil {
			return err
		}
	} else if len(v.Command) != 0 {
		return errors.New("approvalhold: idle snapshot contains a command")
	}
	*h = next
	return nil
}
