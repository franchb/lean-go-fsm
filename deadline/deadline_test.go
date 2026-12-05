package deadline

import (
	"encoding/json"
	"math"
	"testing"

	model "github.com/franchb/lean-go-fsm/deadline/machine"
)

func TestSpentDeadlineRequiresExitAndFreshActivation(t *testing.T) {
	rule := Rule[string, string]{Arm: "enter", Cancel: "exit", Timeout: "close"}
	s, err := rule.Apply(New("socket"), []string{"enter"}, math.MaxUint64)
	if err != nil {
		t.Fatal(err)
	}
	token, due, ok := s.Pending()
	if !ok || due != math.MaxUint64 {
		t.Fatalf("pending: %v %d %v", token, due, ok)
	}
	spent, event, fired := rule.Deliver(s, token, due)
	if !fired || event != "close" || !spent.Active() {
		t.Fatalf("delivery: %v %q %v", spent, event, fired)
	}
	b, err := json.Marshal(spent)
	if err != nil {
		t.Fatal(err)
	}
	var restored Snapshot
	if err := json.Unmarshal(b, &restored); err != nil || restored != spent {
		t.Fatalf("restore spent activation: %v %v", restored, err)
	}
	repeated, err := rule.Apply(restored, []string{"enter"}, due)
	if err != nil || repeated != spent {
		t.Fatalf("duplicate entry: %v %v", repeated, err)
	}
	if next, _, fired := rule.Deliver(repeated, token, due); fired || next != repeated {
		t.Fatal("restored spent activation fired twice")
	}
}

func TestOverflowPreservesTheWholeStep(t *testing.T) {
	rule := Rule[string, string]{Arm: "enter", Cancel: "exit", Delay: 10}
	for _, tc := range []struct {
		generation, now uint64
	}{{1, math.MaxUint64 - 9}, {math.MaxUint64, 10}} {
		before := Snapshot{"socket", model.StateArmed(), model.Data{Activation: tc.generation, Due: 15}}
		after, err := rule.Apply(before, []string{"exit", "enter"}, tc.now)
		if err == nil || after != before {
			t.Fatalf("failed re-entry at %d: %v %v", tc.now, after, err)
		}
	}
}

func TestRestoreRequiresSavedActivationAndAbsoluteDue(t *testing.T) {
	rule := Rule[string, string]{Arm: "enter", Cancel: "exit"}
	armed, err := rule.Apply(New("socket"), []string{"enter"}, 10)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(armed)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"activation", "due"} {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(b, &fields); err != nil {
			t.Fatal(err)
		}
		delete(fields, name)
		broken, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		restored := armed
		if err := json.Unmarshal(broken, &restored); err == nil || restored != armed {
			t.Fatalf("restore without %s: %v, %v", name, restored, err)
		}
	}
}
