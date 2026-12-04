package main

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"github.com/franchb/lean-go-fsm/internal/modeltable"
)

type statePair struct {
	Old string `json:"old"`
	New string `json:"new"`
}

type stepObservation struct {
	Enabled bool     `json:"enabled"`
	State   string   `json:"state"`
	Actions []string `json:"actions"`
}

type witnessReport struct {
	Start        statePair        `json:"start"`
	SharedEvents []string         `json:"shared_events"`
	Found        bool             `json:"found"`
	Events       []string         `json:"events"`
	Old          *stepObservation `json:"old,omitempty"`
	New          *stepObservation `json:"new,omitempty"`
}

func writeWitness(out io.Writer, old, next modelTable, renames map[string]string, from string) error {
	report, err := shortestWitness(old, next, renames, from)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

func observeStep(rows map[handlerKey]transition, state, event string) stepObservation {
	row, enabled := rows[handlerKey{state, event}]
	if !enabled {
		return stepObservation{State: state, Actions: []string{}}
	}
	return stepObservation{Enabled: true, State: row.Target, Actions: row.Actions}
}

type witnessNode struct {
	states statePair
	parent int
	event  string
}

// Keep one predecessor per reachable pair so a deep common prefix is stored once.
func witnessEvents(nodes []witnessNode, at int, last string) []string {
	events := []string{last}
	for nodes[at].parent >= 0 {
		events = append(events, nodes[at].event)
		at = nodes[at].parent
	}
	slices.Reverse(events)
	return events
}

func shortestWitness(old, next modelTable, renames map[string]string, from string) (witnessReport, error) {
	start := statePair{old.Initial, next.Initial}
	if from != "" {
		start = statePair{from, renamedState(from, renames)}
		if !slices.Contains(old.States, start.Old) {
			return witnessReport{}, fmt.Errorf("unknown start state %q in old table", start.Old)
		}
		if !slices.Contains(next.States, start.New) {
			return witnessReport{}, fmt.Errorf("no corresponding start state %q in new table", start.New)
		}
	}
	report := witnessReport{
		Start: start, SharedEvents: sharedNames(old.Events, modeltable.Names(next.Events)), Events: []string{},
	}
	if renamedState(start.Old, renames) != start.New {
		report.Found = true
		return report, nil
	}

	before, after := indexHandlers(old.Transitions), indexHandlers(next.Transitions)
	nodes := []witnessNode{{states: start, parent: -1}}
	seen := map[statePair]bool{start: true}
	for at := 0; at < len(nodes); at++ {
		pair := nodes[at].states
		for _, event := range report.SharedEvents {
			left := observeStep(before, pair.Old, event)
			right := observeStep(after, pair.New, event)
			if left.Enabled != right.Enabled || renamedState(left.State, renames) != right.State || !slices.Equal(left.Actions, right.Actions) {
				report.Found = true
				report.Events = witnessEvents(nodes, at, event)
				report.Old, report.New = &left, &right
				return report, nil
			}
			dest := statePair{left.State, right.State}
			if !seen[dest] {
				seen[dest] = true
				nodes = append(nodes, witnessNode{states: dest, parent: at, event: event})
			}
		}
	}
	return report, nil
}
