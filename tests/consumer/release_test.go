package consumer_test

import (
	"encoding/json"
	"slices"
	"testing"

	release "github.com/franchb/lean-go-fsm/examples/release/machine"
)

func restoreRelease(t *testing.T, state release.State) release.State {
	t.Helper()
	b, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var restored release.State
	if err := json.Unmarshal(b, &restored); err != nil || restored != state {
		t.Fatalf("restore %s returned %v, %v", b, restored, err)
	}
	return restored
}

type releaseObservation struct {
	event   release.Event
	state   release.State
	actions []release.Action
}

func checkReleaseTrace(t *testing.T, steps []releaseObservation, wantPublishes int) release.State {
	t.Helper()
	state, startup := release.Start()
	if state != release.StateWaiting() || len(startup) != 0 {
		t.Fatalf("start returned %v, %v", state, startup)
	}
	var publishes int
	for _, want := range steps {
		next, actions := release.Step(state, want.event)
		if next != want.state || !slices.Equal(actions, want.actions) {
			t.Fatalf("%v + %v returned %v, %v; want %v, %v", state, want.event, next, actions, want.state, want.actions)
		}
		for _, a := range actions {
			if a == release.ActionPublish() {
				publishes++
			}
		}
		state = restoreRelease(t, next)
	}
	if publishes != wantPublishes {
		t.Fatalf("Publish count = %d, want %d", publishes, wantPublishes)
	}
	return state
}

func TestParallelReleaseCompletion(t *testing.T) {
	build, security, both := release.EventApproveBuild(), release.EventApproveSecurity(), release.EventApproveBoth()
	buildOnly, securityOnly, published := release.StateBuildOnly(), release.StateSecurityOnly(), release.StatePublished()
	buildApproved, securityApproved, publish := release.ActionBuildApproved(), release.ActionSecurityApproved(), release.ActionPublish()

	firstBuild := releaseObservation{build, buildOnly, []release.Action{buildApproved}}
	firstSecurity := releaseObservation{security, securityOnly, []release.Action{securityApproved}}
	finishBuild := releaseObservation{build, published, []release.Action{buildApproved, publish}}
	finishSecurity := releaseObservation{security, published, []release.Action{securityApproved, publish}}
	switchToBuild := releaseObservation{release.EventApproveBuildReopenSecurity(), buildOnly, []release.Action{buildApproved, release.ActionSecurityReopened()}}
	switchToSecurity := releaseObservation{release.EventReopenBuildApproveSecurity(), securityOnly, []release.Action{release.ActionBuildReopened(), securityApproved}}

	for _, tc := range []struct {
		name      string
		steps     []releaseObservation
		publishes int
	}{
		{"build then security", []releaseObservation{firstBuild, {build, buildOnly, nil}, finishSecurity}, 1},
		{"security then build", []releaseObservation{firstSecurity, finishBuild}, 1},
		{"both together", []releaseObservation{{both, published, []release.Action{buildApproved, securityApproved, publish}}}, 1},
		{"build finishes while security reopens", []releaseObservation{firstSecurity, switchToBuild}, 0},
		{"security finishes while build reopens", []releaseObservation{firstBuild, switchToSecurity}, 0},
		{"approval after reopen", []releaseObservation{firstSecurity, switchToBuild, finishSecurity}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := checkReleaseTrace(t, tc.steps, tc.publishes)
			if state == published {
				for _, e := range []release.Event{both, switchToBuild.event, switchToSecurity.event} {
					next, actions := release.Step(state, e)
					if release.Enabled(state, e) || next != published || len(actions) != 0 {
						t.Fatalf("after restore, Published + %v returned %v, %v", e, next, actions)
					}
				}
			}
		})
	}
}
