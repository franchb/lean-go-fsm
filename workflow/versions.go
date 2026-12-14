package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Migration adapts one earlier command and reply schema to a current contract.
// Build migrations with Migrate. All callbacks must be deterministic.
type Migration[C, R any] struct {
	schema string
	bind   func(Contract[C, R]) Step
}

// Migrate validates the original wire input with old and uses the current
// handler after conversion. The old handler is never called. The reply is
// projected back to the caller's schema before committing the decision.
func Migrate[Old, Reply, C, R any](old Contract[Old, Reply], upgrade func(Old) (C, error), project func(R) (Reply, error)) Migration[C, R] {
	if upgrade == nil || project == nil {
		return Migration[C, R]{}
	}
	return Migration[C, R]{old.Schema, func(current Contract[C, R]) Step {
		adapted := old
		adapted.Handle = func(raw []byte, input Old) (Result[Reply], error) {
			cmd, err := upgrade(input)
			if err != nil {
				return Result[Reply]{}, Block("migration-failed")
			}
			if current.Validate != nil && current.Validate(cmd) != nil {
				return Result[Reply]{}, Block("invalid-input")
			}
			d, err := current.Handle(raw, cmd)
			if err != nil {
				return Result[Reply]{}, err
			}
			reply, err := project(d.Reply)
			if err != nil {
				return Result[Reply]{}, err
			}
			return Result[Reply]{Snapshot: d.Snapshot, Accepted: d.Accepted, Reason: d.Reason, Effects: d.Effects, Timers: d.Timers, TimerOwners: d.TimerOwners, Reply: reply}, nil
		}
		return adapted.StepOrBlock
	}}
}

// VersionedStep builds a worker for one current and any number of previous
// schemas. Each decoder checks canonical bytes. Unknown schemas block only
// their run. Migrations never rewrite an admission or an existing receipt.
func VersionedStep[C, R any](current Contract[C, R], prior ...Migration[C, R]) (Step, error) {
	if current.Schema == "" || current.Handle == nil {
		return nil, errors.New("missing current workflow schema or handler")
	}
	routes := map[string]Step{current.Schema: current.StepOrBlock}
	for _, m := range prior {
		if m.schema == "" || m.bind == nil {
			return nil, errors.New("incomplete command migration")
		}
		if _, ok := routes[m.schema]; ok {
			return nil, fmt.Errorf("duplicate workflow schema %q", m.schema)
		}
		routes[m.schema] = m.bind(current)
	}
	return func(raw []byte, wire string) (Decision, error) {
		var header struct {
			Schema string `json:"schema"`
		}
		if err := json.Unmarshal([]byte(wire), &header); err != nil || header.Schema == "" {
			return Decision{}, Block("invalid-input")
		}
		step, ok := routes[header.Schema]
		if !ok {
			return Decision{}, Block("unsupported-schema")
		}
		return step(raw, wire)
	}, nil
}
