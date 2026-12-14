package replay

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

const TypedSchema = "lean-go-fsm/typed-table/v1"

// TypedTable is a closed deterministic model. Each state's Steps follow
// Inputs in order, including rejections. IDs are local to one table.
type TypedTable struct {
	Schema  string            `json:"schema"`
	Initial string            `json:"initial"`
	Inputs  []json.RawMessage `json:"inputs"`
	States  []TypedState      `json:"states"`
}
type TypedState struct {
	ID    string          `json:"id"`
	State string          `json:"state"`
	Data  json.RawMessage `json:"data"`
	Steps []TypedEdge     `json:"steps"`
}
type TypedEdge struct {
	Target  string            `json:"target"`
	Enabled *bool             `json:"enabled"`
	Reason  *string           `json:"reason"`
	Effects []json.RawMessage `json:"effects"`
}

func encodeList[T any](xs []T) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, len(xs))
	for i, x := range xs {
		raw, err := json.Marshal(x)
		if err != nil {
			return nil, err
		}
		out[i] = raw
	}
	return out, nil
}

// ExploreTyped enumerates reachable concrete configurations under inputs.
// State equality must capture every future-relevant distinction. The view
// identifies the externally observable state and data. Exceeding limit is
// an error and never produces a partial table.
func ExploreTyped[S comparable, I, D, E any](initial S, inputs []I, limit int, view func(S) (string, D), step func(S, I) (S, bool, string, []E, error)) (TypedTable, error) {
	if len(inputs) == 0 || limit < 1 || view == nil || step == nil {
		return TypedTable{}, fmt.Errorf("expected inputs, positive limit, view and step")
	}
	wires, err := encodeList(inputs)
	if err != nil {
		return TypedTable{}, err
	}
	t := TypedTable{Schema: TypedSchema, Initial: "0", Inputs: wires}
	queue := []S{initial}
	ids := map[S]string{initial: "0"}
	for i := 0; i < len(queue); i++ {
		state := queue[i]
		label, data := view(state)
		raw, err := json.Marshal(data)
		if err != nil {
			return TypedTable{}, err
		}
		row := TypedState{ID: ids[state], State: label, Data: raw}
		for _, input := range inputs {
			dest, ok, reason, effects, err := step(state, input)
			if err != nil {
				return TypedTable{}, err
			}
			if _, seen := ids[dest]; !seen {
				if len(queue) == limit {
					return TypedTable{}, fmt.Errorf("typed state limit %d exceeded", limit)
				}
				ids[dest] = strconv.Itoa(len(queue))
				queue = append(queue, dest)
			}
			args, err := encodeList(effects)
			if err != nil {
				return TypedTable{}, err
			}
			row.Steps = append(row.Steps, TypedEdge{ids[dest], &ok, &reason, args})
		}
		t.States = append(t.States, row)
	}
	if _, err := indexTyped(t); err != nil {
		return TypedTable{}, err
	}
	return t, nil
}

// Keep exact JSON numbers, including integers above 2^53. Object key
// order and whitespace are immaterial. Numeric spellings are significant.
func normalized(raw json.RawMessage) (json.RawMessage, error) {
	if !json.Valid(raw) {
		return nil, fmt.Errorf("invalid or missing JSON payload")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var x any
	if err := decoder.Decode(&x); err != nil {
		return nil, err
	}
	return json.Marshal(x)
}

type typedIndex struct {
	states  map[string]TypedState
	columns map[string]int
}

func indexTyped(t TypedTable) (typedIndex, error) {
	ix := typedIndex{states: map[string]TypedState{}, columns: map[string]int{}}
	if t.Schema != TypedSchema || t.Initial == "" || len(t.Inputs) == 0 {
		return ix, fmt.Errorf("expected complete %s", TypedSchema)
	}
	for i, input := range t.Inputs {
		key, err := normalized(input)
		if err != nil {
			return ix, err
		}
		if _, dup := ix.columns[string(key)]; dup {
			return ix, fmt.Errorf("duplicate input at %d", i)
		}
		ix.columns[string(key)] = i
	}
	for _, s := range t.States {
		if s.ID == "" || s.State == "" || ix.states[s.ID].ID != "" || len(s.Steps) != len(t.Inputs) {
			return ix, fmt.Errorf("invalid, duplicate or incomplete state %q", s.ID)
		}
		data, err := normalized(s.Data)
		if err != nil {
			return ix, err
		}
		s.Data = data
		ix.states[s.ID] = s
	}
	if ix.states[t.Initial].ID == "" {
		return ix, fmt.Errorf("unknown initial state %q", t.Initial)
	}
	for _, s := range ix.states {
		for i, e := range s.Steps {
			if ix.states[e.Target].ID == "" || e.Enabled == nil || e.Reason == nil || e.Effects == nil {
				return ix, fmt.Errorf("invalid edge at %q input %d", s.ID, i)
			}
			for _, effect := range e.Effects {
				if !json.Valid(effect) {
					return ix, fmt.Errorf("invalid effect at %q input %d", s.ID, i)
				}
			}
		}
	}
	return ix, nil
}
