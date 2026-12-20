package tlc

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
)

// TLC repeats the numbered state records in each edge. Require a contiguous
// path with at most one closing edge, checking both copies of every endpoint.
type graph struct {
	Actions [][3]jsontext.Value `json:"action"`
	States  []jsontext.Value    `json:"state"`
}

func parse(data []byte) (graph, error) {
	// Compare JSON objects independent of key order without rounding integers.
	canonical, err := jsontext.AppendFormat(nil, data, jsontext.ReorderRawObjects(true))
	if err != nil {
		return graph{}, fmt.Errorf("tlc: trace: %w", err)
	}
	var doc struct {
		Graph graph `json:"counterexample"`
	}
	if err := json.Unmarshal(canonical, &doc); err != nil {
		return graph{}, fmt.Errorf("tlc: trace: %w", err)
	}
	g := doc.Graph
	n := len(g.States)
	if len(g.Actions) == 0 || (len(g.Actions) != n-1 && len(g.Actions) != n) {
		return graph{}, fmt.Errorf("tlc: expected a nonempty path, got %d states and %d actions", n, len(g.Actions))
	}
	return g, nil
}

func (g graph) endpoint(raw jsontext.Value) (int, jsontext.Value, error) {
	var pair [2]jsontext.Value
	if err := json.Unmarshal(raw, &pair); err != nil {
		return 0, nil, err
	}
	var id int
	if err := json.Unmarshal(pair[0], &id); err != nil || id < 1 || id > len(g.States) || pair[1].Kind() != '{' {
		return 0, nil, fmt.Errorf("expected a state number and record")
	}
	if !bytes.Equal(raw, g.States[id-1]) {
		return 0, nil, fmt.Errorf("inconsistent state %d", id)
	}
	return id, pair[1], nil
}

func (g graph) step(i int) (Step, error) {
	edge := g.Actions[i]
	src, before, err := g.endpoint(edge[0])
	if err != nil {
		return Step{}, fmt.Errorf("source: %w", err)
	}
	dst, after, err := g.endpoint(edge[2])
	if err != nil {
		return Step{}, fmt.Errorf("target: %w", err)
	}
	if src != i+1 || (src < len(g.States) && dst != src+1) {
		return Step{}, fmt.Errorf("unexpected edge %d -> %d", src, dst)
	}
	var action struct {
		Name     string         `json:"name"`
		Context  jsontext.Value `json:"context"`
		Location struct {
			Module string `json:"module"`
			Line   int    `json:"beginLine"`
			Column int    `json:"beginColumn"`
		} `json:"location"`
	}
	if err := json.Unmarshal(edge[1], &action); err != nil {
		return Step{}, fmt.Errorf("action: %w", err)
	}
	if action.Name == "" {
		return Step{}, fmt.Errorf("missing action name")
	}
	return Step{
		Source: src, Target: dst, Action: action.Name,
		Module: action.Location.Module, Line: action.Location.Line, Column: action.Location.Column,
		Before: before, After: after, Context: action.Context,
	}, nil
}
