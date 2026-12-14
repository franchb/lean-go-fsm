package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Contract binds one stable wire schema to concrete Go command and response
// types. Use a new schema when changing their canonical JSON representation.
// Validate must reject invalid inputs before admission. Handle must be pure.
type Contract[C, R any] struct {
	Schema   string
	Validate func(C) error
	Handle   func([]byte, C) (Result[R], error)
}

// Result separates the typed response from the transition it accompanies.
type Result[R any] struct {
	Snapshot    []byte
	Accepted    bool
	Reason      string
	Effects     []Effect
	Timers      []TimerChange
	TimerOwners []string // All live activation keys after this decision.
	Reply       R
}

type envelope[T any] struct {
	Schema string `json:"schema"`
	Value  T      `json:"value"`
}

func encode[T any](schema string, value T) (string, error) {
	if schema == "" {
		return "", errors.New("missing workflow schema")
	}
	b, err := json.Marshal(envelope[T]{schema, value})
	return string(b), err
}

func decode[T any](schema, wire string) (T, error) {
	var e envelope[T]
	if err := json.Unmarshal([]byte(wire), &e); err != nil {
		return e.Value, err
	}
	canonical, err := encode(schema, e.Value)
	if err != nil || wire != canonical {
		return e.Value, fmt.Errorf("expected canonical workflow payload for %q", schema)
	}
	return e.Value, nil
}

// Command constructs the exact identity to pass to Store.Admit.
func (c Contract[C, R]) Command(input C) (string, error) {
	if c.Validate != nil {
		if err := c.Validate(input); err != nil {
			return "", err
		}
	}
	return encode(c.Schema, input)
}

// Step is the callback for Store.ConsumeAny. Encoding failures roll back
// the entire dispatch, leaving the original command pending.
func (c Contract[C, R]) Step(snapshot []byte, wire string) (Decision, error) {
	return c.step(snapshot, wire, false)
}

// StepOrBlock isolates incompatible or invalid input for operator recovery.
// Handler and reply errors retain Step's ordinary retry behavior unless the
// handler explicitly requests Block. Business refusals still commit.
func (c Contract[C, R]) StepOrBlock(snapshot []byte, wire string) (Decision, error) {
	return c.step(snapshot, wire, true)
}

func (c Contract[C, R]) step(snapshot []byte, wire string, isolate bool) (Decision, error) {
	input, err := decode[C](c.Schema, wire)
	if err == nil && c.Validate != nil {
		err = c.Validate(input)
	}
	if err != nil && isolate {
		return Decision{}, Block("invalid-input")
	}
	if err != nil {
		return Decision{}, err
	}
	if c.Handle == nil {
		return Decision{}, errors.New("missing workflow handler")
	}
	d, err := c.Handle(snapshot, input)
	if err != nil {
		return Decision{}, err
	}
	reply, err := encode(c.Schema, d.Reply)
	if err != nil {
		return Decision{}, err
	}
	return Decision{Snapshot: d.Snapshot, Accepted: d.Accepted, Reason: d.Reason, Effects: d.Effects, Timers: d.Timers, TimerOwners: d.TimerOwners, Reply: reply}, nil
}

// Response decodes the stored result without rerunning the handler. Pending
// and historical version-only receipts have no typed response.
func (c Contract[C, R]) Response(r Receipt) (R, error) {
	var zero R
	if !r.Committed || r.Reply == "" {
		return zero, errors.New("no committed typed reply")
	}
	if _, err := decode[C](c.Schema, r.Input); err != nil {
		return zero, err
	}
	return decode[R](c.Schema, r.Reply)
}
