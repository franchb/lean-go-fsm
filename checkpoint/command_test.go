package checkpoint

import (
	"errors"
	"testing"
)

func TestSourceOperationIdentity(t *testing.T) {
	a := Ticket{7, 10, 99, 1}
	b := a
	b.Attempt = 42
	id, err := a.Operation("in/0")
	if err != nil || id != "source1/aW4vMA/7/10/99" {
		t.Fatal(id, err)
	}
	if retry, err := b.Operation("in/0"); err != nil || retry != id {
		t.Fatal(retry, err)
	}
	for _, other := range []Ticket{{8, 10, 99, 1}, {7, 11, 99, 1}, {7, 10, 98, 1}} {
		if got, err := other.Operation("in/0"); err != nil || got == id {
			t.Fatal(got, err)
		}
	}
	if other, err := a.Operation("in/1"); err != nil || other == id {
		t.Fatal(other, err)
	}
	for _, stream := range []string{"", "\xff"} {
		if _, err := a.Operation(stream); err == nil {
			t.Fatal("invalid stream")
		}
	}
}

func TestConfirmCommandEvidence(t *testing.T) {
	r := New(7, 5, 0)
	load(t, r, Occurrence{10, 1})
	ticket := issue(t, r, 10, true)
	q := Command{"in", "run", "cancel", []byte("owner")}
	op, _ := ticket.Operation(q.Stream)
	good := CommandRecord{q.Workflow, op, q.Event, q.Input, true}
	record := good
	var failure error
	lookup := func(w, id string) (CommandRecord, error) {
		if w != q.Workflow || id != op {
			t.Fatal(w, id)
		}
		return record, failure
	}
	for _, mutate := range []func(*CommandRecord){
		func(c *CommandRecord) { c.Event = "ack" },
		func(c *CommandRecord) { c.Workflow = "other" },
		func(c *CommandRecord) { c.Input = []byte("other") },
		func(c *CommandRecord) { c.Operation = "other" },
	} {
		record = good
		mutate(&record)
		if !errors.Is(r.ConfirmCommand(ticket, q, lookup), ErrCommandMismatch) {
			t.Fatal(record)
		}
		expect(t, r, 5, 5, 5)
	}
	record = good
	record.Committed = false
	if !errors.Is(r.ConfirmCommand(ticket, q, lookup), ErrCommandPending) {
		t.Fatal("tentative command")
	}
	record = good
	failure = errors.New("read failed")
	if !errors.Is(r.ConfirmCommand(ticket, q, lookup), failure) {
		t.Fatal("ignored lookup error")
	}
	expect(t, r, 5, 5, 5)
	failure = nil
	if err := r.ConfirmCommand(ticket, q, lookup); err != nil {
		t.Fatal(err)
	}
	expect(t, r, 5, 10, 10)
	if !errors.Is(r.ConfirmCommand(ticket, q, nil), ErrStaleTicket) {
		t.Fatal("already confirmed")
	}
}
