package childwork

import (
	"errors"
	"math"
	"testing"
)

func TestSlotExhaustion(t *testing.T) {
	var zero Slots[string]
	if _, err := zero.Checkpoint(); !errors.Is(err, ErrSlots) {
		t.Fatal(err)
	}
	p, err := NewSlots("instance", "io")
	if err != nil {
		t.Fatal(err)
	}
	s := p.sessions["io"]
	s.Attempt = math.MaxUint64 - 1
	p.sessions["io"] = s
	last, err := p.Request("io")
	if err != nil || last.Generation != math.MaxUint64 || !p.Cancel(last) {
		t.Fatal(last, err)
	}
	raw, err := p.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	p, err = RestoreSlots("instance", raw, "io")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Request("io"); !errors.Is(err, ErrSlotExhausted) || p.Reply(last) {
		t.Fatal(err)
	}
	for _, ids := range [][]string{{"io", "extra"}, {"other"}, {"io", "io"}, nil} {
		if _, err := RestoreSlots("instance", raw, ids...); err == nil {
			t.Fatal(ids)
		}
	}
	if _, err := RestoreSlots("instance", raw[:len(raw)-1], "io"); err == nil {
		t.Fatal("corrupt checkpoint")
	}
}
