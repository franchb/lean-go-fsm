package consumer_test

import (
	"encoding/json"
	"math"
	"testing"

	a "example.org/fsm-consumer/uploadadapter"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
	"github.com/franchb/lean-go-fsm/replay"
)

type observableEffect struct {
	Kind    string
	Payload m.Data
}

func finiteUpload(t *testing.T, mutation string) replay.TypedTable {
	t.Helper()
	inputs := []a.Command{{Input: m.InputBegin(42)}, {Input: m.InputSent(math.MaxUint64)}, {Input: m.InputAck(42, math.MaxUint64-1)}, {Input: m.InputAck(42, math.MaxUint64)}}
	view := func(s a.Snapshot) (string, m.Data) { return s.State.String(), s.Data }
	step := func(s a.Snapshot, in a.Command) (a.Snapshot, bool, string, []observableEffect, error) {
		d := m.ExplainInput(s.State, s.Data, in.Input)
		reason := d.Reason.String()
		if mutation == "reason" && d.Reason == m.RejectionReasonStaleAck() {
			reason = m.RejectionReasonFutureAck().String()
		}
		var effects []observableEffect
		for _, e := range d.Effects {
			p := e.Payload
			if mutation == "payload" && e.Kind == m.ActionCommit() {
				p.Attempt--
			}
			effects = append(effects, observableEffect{e.Kind.String(), p})
		}
		return a.Snapshot{State: d.State, Data: d.Data}, d.Accepted(), reason, effects, nil
	}
	table, err := replay.ExploreTyped(a.Snapshot{State: m.Initial()}, inputs, 100, view, step)
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func TestTypedDiff(t *testing.T) {
	old := finiteUpload(t, "")
	for _, mutation := range []string{"", "reason", "payload"} {
		next := finiteUpload(t, mutation)
		w, err := replay.DiffTyped(old, next)
		if err != nil || w.Found != (mutation != "") {
			t.Fatal(mutation, w, err)
		}
		if !w.Found {
			continue
		}
		if len(w.Inputs) != 3 {
			t.Fatal(mutation, w)
		}
		var events []a.Command
		for _, input := range w.Inputs {
			var cmd a.Command
			if err := json.Unmarshal(input, &cmd); err != nil {
				t.Fatal(err)
			}
			events = append(events, cmd)
		}
		final := uint64(math.MaxUint64)
		if mutation == "reason" {
			final--
			if *w.Old.Reason == *w.New.Reason {
				t.Fatal(w)
			}
		}
		if events[0].Input != m.InputBegin(42) || events[1].Input != m.InputSent(math.MaxUint64) || events[2].Input != m.InputAck(42, final) {
			t.Fatal(events)
		}
		if mutation == "payload" && string(w.Old.Effects[1]) == string(w.New.Effects[1]) {
			t.Fatal(w)
		}
	}
}
