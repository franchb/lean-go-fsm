package gotable

import (
	"fmt"
	"slices"
	"strings"
)

// Requests declares a fixed set of single-use attempt IDs. Each can be
// requested once and retired by a matching reply or cancellation.
type Requests[ID ~string] struct {
	Name string `json:"name"`
	IDs  []ID   `json:"ids"`
}

type RequestSpec = Requests[string]

// Table enumerates fresh, pending and retired for each ID. The complete
// product has 3^n states and 3n events. Use a new ID for each retry.
func (r Requests[ID]) Table() (Table[string, string, string], error) {
	spec := RequestSpec{Name: r.Name, IDs: names(r.IDs)}
	t, err := spec.lower()
	if err != nil {
		return Table[string, string, string]{}, err
	}
	t.Requests = &spec
	return t, nil
}

// AttemptInput is an operation addressed to one ID.
type AttemptInput struct {
	Label, Operation, ID string
	Index                int
}

func (r Requests[ID]) Inputs() []AttemptInput {
	var result []AttemptInput
	for i, id := range r.IDs {
		for _, op := range []string{"request", "reply", "cancel"} {
			result = append(result, AttemptInput{op + string(id), op, string(id), i})
		}
	}
	return result
}

type AttemptState struct {
	Label  string
	Phases []string
}

func (r Requests[ID]) Configs() []AttemptState {
	if len(r.IDs) > 6 {
		return nil
	}
	states := []AttemptState{{Label: "work"}}
	for range r.IDs {
		var next []AttemptState
		for _, s := range states {
			for _, phase := range []string{"Fresh", "Pending", "Retired"} {
				next = append(next, AttemptState{s.Label + phase[:1], append(slices.Clone(s.Phases), phase)})
			}
		}
		states = next
	}
	return states
}

func (r Requests[ID]) lower() (Table[string, string, string], error) {
	t := Table[string, string, string]{Name: r.Name}
	if len(r.IDs) == 0 || len(r.IDs) > 6 {
		return t, fmt.Errorf("requests need 1 to 6 attempt IDs")
	}
	if _, err := inventory("attempt ID", r.IDs); err != nil {
		return t, err
	}
	t.Initial = "work" + strings.Repeat("F", len(r.IDs))
	inputs := r.Inputs()
	for _, e := range inputs {
		t.Events = append(t.Events, e.Label)
	}
	for _, id := range r.IDs {
		t.Actions = append(t.Actions, "send"+string(id), "complete"+string(id))
	}
	for _, s := range r.Configs() {
		t.States = append(t.States, s.Label)
		for _, e := range inputs {
			if row, ok := s.offer(e); ok {
				t.Rows = append(t.Rows, row)
			}
		}
	}
	_, err := t.Compile()
	return t, err
}

func (s AttemptState) offer(e AttemptInput) (Row[string, string, string], bool) {
	row := Row[string, string, string]{Source: s.Label, Event: e.Label}
	phase := s.Phases[e.Index]
	target := []byte(s.Label)
	index := len("work") + e.Index
	switch {
	case phase == "Fresh" && e.Operation == "request":
		target[index] = 'P'
		row.Actions = []string{"send" + e.ID}
	case phase == "Pending" && e.Operation == "reply":
		target[index] = 'R'
		row.Actions = []string{"complete" + e.ID}
	case phase == "Pending" && e.Operation == "cancel":
		target[index] = 'R'
	default:
		return row, false
	}
	row.Target = string(target)
	return row, true
}
