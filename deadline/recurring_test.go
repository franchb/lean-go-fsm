package deadline

import (
	"encoding/json"
	"errors"
	"math"
	"testing"

	model "github.com/franchb/lean-go-fsm/deadline/recurring/machine"
)

func TestRecurringTickLimits(t *testing.T) {
	rule := RecurringRule[string, string]{Arm: "enter", Cancel: "exit", Period: 1, Tick: "tick"}
	before, err := rule.Apply(NewRecurring("poll"), []string{"enter"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := before.Pending()
	last, event, fired, err := rule.Deliver(before, first, math.MaxUint64-1)
	token, pending := last.Pending()
	if err != nil || !fired || event != "tick" || !pending || token.Due != math.MaxUint64 {
		t.Fatalf("last representable tick = %v, %q, %v, %v", token, event, fired, err)
	}
	if s, event, fired, err := rule.Deliver(last, token, math.MaxUint64); !errors.Is(err, ErrExhausted) || s != last || fired || event != "" {
		t.Fatalf("overflowing tick = %v, %q, %v, %v", s, event, fired, err)
	}
	for _, tc := range []struct{ activation, now uint64 }{{1, math.MaxUint64}, {math.MaxUint64, 1}} {
		active := last
		active.data.Activation = tc.activation
		if s, err := rule.Apply(active, []string{"exit", "enter"}, tc.now); !errors.Is(err, ErrExhausted) || s != active {
			t.Fatalf("overflowing re-entry = %v, %v", s, err)
		}
	}
	rule.Period = 0
	if s, err := rule.Apply(last, []string{"exit", "enter"}, 0); err == nil || s != last {
		t.Fatalf("zero period on re-entry = %v, %v", s, err)
	}
}

func TestRecurringSnapshotValidation(t *testing.T) {
	s := RecurringSnapshot{"poll", model.StateArmed(), model.Data{Activation: 3, Due: math.MaxUint64, Period: 10}}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var restored RecurringSnapshot
	if err := json.Unmarshal(b, &restored); err != nil || restored != s {
		t.Fatalf("restore at maximum tick = %v, %v", restored, err)
	}
	for _, invalid := range []struct{ field, value string }{
		{"period", "null"}, {"period", "0"}, {"due", "9"}, {"activation", "0"},
		{"phase", `{"version":1,"machine":"Recurring","state":"Inactive"}`},
	} {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(b, &fields); err != nil {
			t.Fatal(err)
		}
		fields[invalid.field] = json.RawMessage(invalid.value)
		broken, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(broken, &restored); err == nil || restored != s {
			t.Fatalf("invalid %s accepted or changed snapshot: %v, %v", invalid.field, restored, err)
		}
	}
}
