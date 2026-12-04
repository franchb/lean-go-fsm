package upgrade_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	candidate "example.org/upload-upgrade/revised"
	next "example.org/upload-upgrade/revised/machine"
	"github.com/franchb/lean-go-fsm/examples/upload"
	old "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

type observation struct {
	State   string
	Enabled bool
	Actions []string
}

type witness struct {
	Start        struct{ Old, New string }
	Found        bool
	Events       []string
	SharedEvents []string `json:"shared_events"`
	Old, New     *observation
}

func loadJSON(t *testing.T, file string, target any) {
	t.Helper()
	if err := json.Unmarshal(readFixture(t, file), target); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
}

func observe[S, E, A fmt.Stringer](state S, event E, enabled func(S, E) bool, step func(S, E) (S, []A)) (S, observation) {
	dest, actions := step(state, event)
	names := make([]string, len(actions))
	for i, a := range actions {
		names[i] = a.String()
	}
	return dest, observation{dest.String(), enabled(state, event), names}
}

func TestReplayUploadWitness(t *testing.T) {
	var before upload.Session
	var after candidate.Session
	loadJSON(t, "retained-snapshot.json", &before)
	loadJSON(t, "retained-snapshot.json", &after)
	events := map[string]struct {
		old old.Event
		new next.Event
	}{
		"Upload.Event.Begin":  {old.EventBegin(), next.EventBegin()},
		"Upload.Event.Sent":   {old.EventSent(), next.EventSent()},
		"Upload.Event.Pause":  {old.EventPause(), next.EventPause()},
		"Upload.Event.Resume": {old.EventResume(), next.EventResume()},
	}
	for _, tc := range []struct {
		report string
		left   old.State
		right  next.State
		want   []string
	}{
		{"upload-witness.json", old.Initial(), next.Initial(), []string{"Upload.Event.Begin", "Upload.Event.Sent", "Upload.Event.Pause", "Upload.Event.Resume"}},
		{"paused-witness.json", before.State, after.State, []string{"Upload.Event.Resume"}},
	} {
		t.Run(tc.report, func(t *testing.T) {
			var w witness
			loadJSON(t, tc.report, &w)
			l, r := tc.left, tc.right
			if !w.Found || !slices.Equal(w.Events, tc.want) || w.Start.Old != l.String() || w.Start.New != r.String() {
				t.Fatalf("unexpected start or witness: %+v", w)
			}
			var a, b observation
			for i, id := range w.Events {
				e := events[id]
				l, a = observe(l, e.old, old.Enabled, old.Step)
				r, b = observe(r, e.new, next.Enabled, next.Step)
				if i+1 < len(w.Events) && !reflect.DeepEqual(a, b) {
					t.Fatalf("earlier difference at %s: %+v versus %+v", id, a, b)
				}
			}
			if !reflect.DeepEqual(w.Old, &a) || !reflect.DeepEqual(w.New, &b) ||
				!slices.Equal(a.Actions, []string{old.ActionArmTimer().String()}) ||
				!slices.Equal(b.Actions, []string{next.ActionSendPart().String()}) {
				t.Fatalf("reported %+v/%+v, replayed %+v/%+v", w.Old, w.New, a, b)
			}
		})
	}
}

func TestRenamedConnectionHasNoWitness(t *testing.T) {
	var w witness
	loadJSON(t, "connection-witness.json", &w)
	if w.Found || w.Start.Old != "Connection.State.Connecting" || w.Start.New != "Connection.State.Dialing" {
		t.Fatalf("unexpected witness from renamed state: %+v", w)
	}
}

func TestSharedRolloutEventsHaveNoWitness(t *testing.T) {
	var w witness
	loadJSON(t, "rollout-witness.json", &w)
	shared := []string{"Rollout.Event.ContainersReady", "Rollout.Event.ContainersNotReady", "Rollout.Event.TargetHealthy", "Rollout.Event.TargetUnhealthy"}
	if w.Found || w.Events == nil || len(w.Events) != 0 || !slices.Equal(w.SharedEvents, shared) {
		t.Fatalf("unexpected rollout witness: %+v", w)
	}
	lines := strings.Split(string(readFixture(t, "rollout-diff.txt")), "\n")
	for _, name := range []string{"ObserveNeitherReady", "ObserveContainersOnly", "ObserveTargetOnly", "ObserveBothReady"} {
		if !slices.Contains(lines, fmt.Sprintf(`+ event "Rollout.Event.%s"`, name)) {
			t.Errorf("missing new event %s in structural diff", name)
		}
	}
}
