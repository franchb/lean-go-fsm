package policy_test

import (
	"bytes"
	"slices"
	"testing"

	p "example.org/policy"
	m "example.org/policy/timed"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestTimedChild(t *testing.T) {
	chart, err := p.TimedHandshake()
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err = chart.Write(&b); err != nil {
		t.Fatal(err)
	}
	doc := b.String()
	live, err := gotable.StartTimedCalls(doc, "order-1")
	if err != nil {
		t.Fatal(err)
	}
	s := m.Initial()
	step := func(e string, code m.Event, now uint64) {
		t.Helper()
		d, err := live.Dispatch(e, now)
		if err != nil || !d.Handled || !m.Enabled(s, code) {
			t.Fatal(e, d, err)
		}
		next, actions := m.Step(s, code)
		checkChildLog(t, actions, d.Actions)
		s = next
	}
	pending := func(want string, due uint64) gotable.ChildTimeout {
		t.Helper()
		ticket, at, ok := live.Pending("expired")
		if !ok || at != due || ticket.Site != want {
			t.Fatal(at, ticket)
		}
		return ticket
	}
	ignore := func(ticket gotable.ChildTimeout, now uint64) {
		t.Helper()
		before, _ := live.Checkpoint()
		d, err := live.Deliver(ticket, now)
		after, _ := live.Checkpoint()
		if err != nil || d.Handled || len(d.Actions) != 0 || !bytes.Equal(before, after) {
			t.Fatal("unexpected timeout", ticket, d, err)
		}
	}
	step("provision", m.EventProvision(), 10)
	old := pending("setup", 15)
	step("advance", m.EventAdvance(), 11)
	step("cancel", m.EventCancel(), 12)
	ignore(old, 15)
	step("again", m.EventAgain(), 16)
	step("connect", m.EventConnect(), 17)
	second := pending("reconnect", 22)
	raw, err := live.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	live, err = gotable.RestoreTimedCalls(doc, "order-1", raw)
	if err != nil || second != pending("reconnect", 22) {
		t.Fatal(err)
	}
	ignore(old, 20)
	ignore(second, 21)
	if d, err := live.Dispatch("expired", 22); err != nil || d.Handled {
		t.Fatal("forged input", err)
	}
	step("accept", m.EventAccept(), 22)
	step("again", m.EventAgain(), 23)
	step("connect", m.EventConnect(), 24)
	third := pending("reconnect", 29)
	if third.Invocation == second.Invocation {
		t.Fatal(third)
	}
	ignore(second, 26)
	step("restart", m.EventRestart(), 27)
	fourth := pending("reconnect", 32)
	if fourth.Invocation != third.Invocation || fourth.Token == third.Token {
		t.Fatal(fourth)
	}
	ignore(third, 30)
	d, err := live.Deliver(fourth, 32)
	end, actions := m.Step(s, m.EventExpired())
	if err != nil || !d.Handled || d.State != "offline" || end != m.StateOffline() {
		t.Fatal(d, err)
	}
	checkChildLog(t, actions, d.Actions)
	ignore(fourth, 40)
}
func checkChildLog(t *testing.T, actions []m.Action, want []string) {
	t.Helper()
	labels := map[m.Action]string{m.ActionOpen(): "open", m.ActionCheck(): "check", m.ActionArm(): "arm", m.ActionDisarm(): "disarm", m.ActionStop(): "stop", m.ActionClose(): "close", m.ActionResume(): "resume"}
	if !slices.EqualFunc(actions, want, func(a m.Action, b string) bool { return labels[a] == b }) {
		t.Fatal(actions, want)
	}
}
