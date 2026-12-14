package saga

import "testing"

func TestLateResult(t *testing.T) {
	for _, success := range []bool{true, false} {
		c := Cancellation{Confirmed: []string{"undo-A"}, Waiting: &Outstanding{Key: "B", Undo: "undo-B"}}
		if _, ok := c.Next(); ok || c.Complete() || c.Ack("undo-A") || c.Settle("wrong", true) {
			t.Fatal("overtook unresolved B")
		}
		if !c.Settle("B", success) || c.Settle("B", true) {
			t.Fatal("settlement must match once")
		}
		if success && (c.Ack("undo-A") || !c.Ack("undo-B") || c.Ack("undo-B")) {
			t.Fatal("incorrect reverse order")
		}
		if !c.Ack("undo-A") || !c.Complete() || c.Ack("undo-A") {
			t.Fatal("incorrect final acknowledgement")
		}
	}
}
