package policy_test

import (
	"errors"
	"testing"

	"github.com/franchb/lean-go-fsm/childwork"
)

func TestReusableSlots(t *testing.T) {
	type Slot string
	const a, b Slot = "scan", "index"
	pool, err := childwork.NewSlots("order-9", a, b)
	if err != nil {
		t.Fatal(err)
	}
	first, err := pool.Request(a)
	if err != nil {
		t.Fatal(err)
	}
	other, err := pool.Request(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Request(a); !errors.Is(err, childwork.ErrSlotBusy) {
		t.Fatal(err)
	}
	if !pool.Cancel(first) {
		t.Fatal("cancel")
	}
	second, err := pool.Request(a)
	if err != nil || second.Generation != 2 {
		t.Fatal(second, err)
	}
	raw, err := pool.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	pool, err = childwork.RestoreSlots("order-9", raw, b, a)
	if err != nil {
		t.Fatal(err)
	}
	wrong := second
	wrong.Instance = "order-8"
	if pool.Reply(wrong) || pool.Reply(first) || pool.Cancel(first) {
		t.Fatal("stale")
	}
	if current, active := pool.Pending(b); !active || other != current {
		t.Fatal(current)
	}
	if !pool.Reply(second) || pool.Reply(second) || !pool.Reply(other) {
		t.Fatal("completion")
	}
	for i := uint64(3); i <= 100; i++ {
		ticket, err := pool.Request(a)
		if err != nil || ticket.Generation != i || !pool.Reply(ticket) {
			t.Fatal(ticket, err)
		}
	}
}
