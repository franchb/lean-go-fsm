package door_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"example.org/door"
	m "example.org/door/vetomachine"
	"github.com/looplab/fsm"
)

func TestSynchronousVeto(t *testing.T) {
	var notifications []string
	original := door.NewRelease(func(id string) { notifications = append(notifications, id) })
	state := m.Initial()
	for _, row := range []struct {
		name      string
		event     m.Event
		flag      bool
		available bool
		reason    string
		after     string
		audit     []string
	}{
		{"override", m.EventOverride(), true, true, "denied", "review", []string{"override"}},
		{"release", m.EventRelease(), true, true, "locked", "review", []string{"requested", "seen"}},
		{"ping", m.EventPing(), true, true, "", "review", []string{"seen", "done"}},
		{"release", m.EventRelease(), false, true, "", "sent", []string{"requested", "seen", "left", "sent", "done"}},
		{"release", m.EventRelease(), false, false, "", "sent", nil},
	} {
		notifications = nil
		if original.Can(row.name) != row.available || m.Enabled(state, row.event) != row.available {
			t.Fatalf("availability for %s", row.name)
		}
		result := m.Dispatch(state, row.event, row.flag)
		err := original.Event(t.Context(), row.name, row.flag)
		if row.reason != "" {
			var canceled fsm.CanceledError
			if !errors.As(err, &canceled) || canceled.Err == nil || canceled.Err.Error() != row.reason ||
				result.Outcome.String() != "LooplabNewRelease.VetoOutcome.Cancel_"+row.reason {
				t.Fatalf("%s: outcome %s, error %v", row.name, result.Outcome, err)
			}
		} else {
			checkUpstreamError(t, err, row.available, state == result.State)
			if (row.available && !result.Outcome.IsPassed()) || (!row.available && !result.Outcome.IsMissing()) {
				t.Fatal(result.Outcome)
			}
		}
		if original.Current() != row.after || strings.ToLower(strings.TrimPrefix(result.State.String(), "LooplabNewRelease.State.")) != row.after ||
			!slices.Equal(notifications, row.audit) || !slices.EqualFunc(result.Actions, row.audit, func(a m.Action, id string) bool {
			return strings.ToLower(strings.TrimPrefix(a.String(), "LooplabNewRelease.Action.")) == id
		}) {
			t.Fatalf("%s: state %s, original %s, audit %v, original %v, want %v", row.name, result.State, original.Current(), result.Actions, notifications, row.audit)
		}
		state = result.State
	}
}
