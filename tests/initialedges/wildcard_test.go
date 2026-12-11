package job_test

import (
	"context"
	"slices"
	"testing"

	protocol "example.org/job/protocol"
	"github.com/stateforward/hsm.go"
)

type session struct {
	hsm.HSM
	handled bool
	effects []protocol.Action
}

func sessionModel() hsm.FinalizedModel {
	lifecycle := func(action protocol.Action) func(context.Context, *session, hsm.Event) {
		return func(_ context.Context, sm *session, _ hsm.Event) {
			sm.effects = append(sm.effects, action)
		}
	}
	// Stateforward also completes dispatch for a miss. Record the transition callback
	// separately so a targetless, silent match still has observable acceptance.
	selected := func(actions ...protocol.Action) func(context.Context, *session, hsm.Event) {
		return func(_ context.Context, sm *session, _ hsm.Event) {
			sm.handled = true
			sm.effects = append(sm.effects, actions...)
		}
	}
	return hsm.Define("Protocol",
		hsm.Initial(hsm.Target("session")),
		hsm.State("session", hsm.Exit(lifecycle(protocol.ActionExitSession())),
			hsm.Initial(hsm.Target("open")),
			hsm.Transition(hsm.On("cancel"), hsm.Target("../cancelled"), hsm.Effect(selected(protocol.ActionCancel()))),
			hsm.Transition(hsm.On("guarded"), hsm.Guard(func(context.Context, *session, hsm.Event) bool { return false }),
				hsm.Target("../cancelled"), hsm.Effect(selected(protocol.ActionCancel()))),
			hsm.Transition(hsm.On("ping"), hsm.Effect(selected())),
			hsm.Transition(hsm.On(hsm.AnyEvent), hsm.Guard(func(_ context.Context, _ *session, e hsm.Event) bool {
				return e.Name == "outer" || e.Name == "other"
			}), hsm.Target("../audit"), hsm.Effect(selected(protocol.ActionAudit()))),
			hsm.State("open", hsm.Exit(lifecycle(protocol.ActionExitOpen())),
				hsm.Transition(hsm.On(hsm.AnyEvent), hsm.Guard(func(_ context.Context, _ *session, e hsm.Event) bool {
					return e.Name == "cancel" || e.Name == "guarded" || e.Name == "other" || e.Name == "ping"
				}), hsm.Target("../../quarantine"), hsm.Effect(selected(protocol.ActionQuarantine()))))),
		hsm.State("cancelled", hsm.Entry(lifecycle(protocol.ActionEnterCancelled()))),
		hsm.State("quarantine", hsm.Entry(lifecycle(protocol.ActionEnterQuarantine()))),
		hsm.State("audit", hsm.Entry(lifecycle(protocol.ActionEnterAudit()))))
}

func TestWildcardPrecedence(t *testing.T) {
	leaving := func(action, entry protocol.Action) []protocol.Action {
		return []protocol.Action{protocol.ActionExitOpen(), protocol.ActionExitSession(), action, entry}
	}
	model := sessionModel()
	for _, tc := range []struct {
		event   string
		input   protocol.Event
		active  string
		state   protocol.State
		enabled bool
		effects []protocol.Action
	}{
		{"cancel", protocol.EventCancel(), "cancelled", protocol.StateCancelled(), true,
			leaving(protocol.ActionCancel(), protocol.ActionEnterCancelled())},
		{"guarded", protocol.EventGuarded(), "quarantine", protocol.StateQuarantine(), true,
			leaving(protocol.ActionQuarantine(), protocol.ActionEnterQuarantine())},
		{"other", protocol.EventOther(), "quarantine", protocol.StateQuarantine(), true,
			leaving(protocol.ActionQuarantine(), protocol.ActionEnterQuarantine())},
		{"outer", protocol.EventOuter(), "audit", protocol.StateAudit(), true,
			leaving(protocol.ActionAudit(), protocol.ActionEnterAudit())},
		{"unknown", protocol.EventUnknown(), "session/open", protocol.StateOpen(), false, nil},
		{"ping", protocol.EventPing(), "session/open", protocol.StateOpen(), true, nil},
	} {
		t.Run(tc.event, func(t *testing.T) {
			sm := hsm.Started(t.Context(), &session{}, &model)
			t.Cleanup(func() { <-hsm.Stop(context.Background(), sm) })
			state, startup := protocol.Start()
			if sm.State() != "/Protocol/session/open" || state != protocol.StateOpen() || !slices.Equal(startup, sm.effects) {
				t.Fatalf("startup: Stateforward %s %v, generated %v %v", sm.State(), sm.effects, state, startup)
			}
			if err := <-hsm.Dispatch(t.Context(), sm, hsm.Event{Name: tc.event}); err != nil {
				t.Fatal(err)
			}
			enabled := protocol.Enabled(state, tc.input)
			next, actions := protocol.Step(state, tc.input)
			if sm.State() != "/Protocol/"+tc.active || next != tc.state || sm.handled != tc.enabled ||
				enabled != sm.handled || !slices.Equal(sm.effects, tc.effects) || !slices.Equal(actions, sm.effects) {
				t.Fatalf("Stateforward %s enabled=%v effects=%v, generated %v enabled=%v effects=%v, want %s enabled=%v effects=%v",
					sm.State(), sm.handled, sm.effects, next, enabled, actions, tc.active, tc.enabled, tc.effects)
			}
		})
	}
}
