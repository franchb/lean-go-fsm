package reservation_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/gotable"
)

func reservationDoc(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("effective.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMonitorReplies(t *testing.T) {
	doc := reservationDoc(t)
	live, err := gotable.StartMonitorPair(doc, "new", nil)
	if err != nil {
		t.Fatal(err)
	}
	d := gotable.ObservedDecision{Observation: gotable.Observation{Event: "reserveUnavailable", Handled: true, State: "declined"}, Result: "SoldOut"}
	if err = live.Observe(d.Observation); !errors.Is(err, gotable.ErrDiverged) {
		t.Fatal("missing reply", err)
	}
	if err = live.ObserveDecision(d); err != nil {
		t.Fatal(err)
	}
	raw, err := live.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	live, err = gotable.RestoreMonitorPair(doc, raw, 1)
	if err != nil {
		t.Fatal(err)
	}
	d.Event = "retry"
	d.Result = "Reserved"
	if err = live.ObserveDecision(d); !errors.Is(err, gotable.ErrDiverged) {
		t.Fatal(err)
	}
	after, err := live.Checkpoint()
	if err != nil || !bytes.Equal(after, raw) {
		t.Fatal("mismatch advanced checkpoint", err)
	}
	d.Result = "SoldOut"
	if err = gotable.ReplayDecisions(live, []gotable.ObservedDecision{d}); err != nil {
		t.Fatal(err)
	}
}

func TestDecisionFixtures(t *testing.T) {
	raw, err := os.ReadFile("monitor.json")
	if err != nil {
		t.Fatal(err)
	}
	var suite gotable.MonitorSuite
	if err = json.Unmarshal(raw, &suite); err != nil {
		t.Fatal(err)
	}
	if len(suite.Cases) != 15 || suite.Schema != "lean-go-fsm/monitor-fixtures/v2" {
		t.Fatal(len(suite.Cases), suite.Schema)
	}
	doc := reservationDoc(t)
	corrupt := false
	run := func(path []string, cmd string) (gotable.Memory, gotable.ObservedDecision, gotable.Memory, error) {
		live, err := gotable.StartMonitorPair(doc, "new", nil)
		if err != nil {
			t.Fatal(err)
		}
		handler := reservationHandler(false)
		offset := 0
		send := func(e string) gotable.ObservedDecision {
			h, result, err := handler.Send("id", event+strings.ToUpper(e[:1])+e[1:])
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := handler.Observe()
			if err != nil {
				t.Fatal(err)
			}
			state := map[string]string{initial: "new", held: "held", declined: "declined"}[snapshot.State]
			var actions []string
			for _, a := range snapshot.Actions[offset:] {
				actions = append(actions, strings.ToLower(strings.TrimPrefix(a, "GoReservation.Action.")))
			}
			offset = len(snapshot.Actions)
			d := gotable.ObservedDecision{Observation: gotable.Observation{Event: e, Handled: h, State: state, Actions: actions}, Result: result}
			if err := live.ObserveDecision(d); err != nil {
				t.Fatal(err)
			}
			return d
		}
		for _, e := range path {
			send(e)
		}
		before := live.Memory()
		d := send(cmd)
		if corrupt && cmd == "retry" && d.Handled {
			d.Result = "Reserved"
		}
		return before, d, live.Memory(), nil
	}
	if err = suite.CheckDecisions(run); err != nil {
		t.Fatal(err)
	}
	corrupt = true
	if err = suite.CheckDecisions(run); !errors.Is(err, gotable.ErrDiverged) {
		t.Fatal(err)
	}
}
