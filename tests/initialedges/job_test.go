package job_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	job "example.org/job/machine"
	"github.com/stateforward/hsm.go"
)

type application struct{ hsm.HSM }

func stateforward(t *testing.T, log *[]job.Action) *application {
	t.Helper()
	cb := func(action job.Action) func(context.Context, *application, hsm.Event) {
		return func(context.Context, *application, hsm.Event) { *log = append(*log, action) }
	}
	model := hsm.Define("Ship",
		hsm.Initial(hsm.Target("job")),
		hsm.State("idle",
			hsm.Transition(hsm.On("fresh"), hsm.Target("../job")),
			hsm.Transition(hsm.On("nested"), hsm.Target("../job/inner")),
			hsm.Transition(hsm.On("direct"), hsm.Target("../job/inner/review"))),
		hsm.State("job", hsm.Entry(cb(job.ActionEnterJob())),
			hsm.Initial(hsm.Target("inner"), hsm.Effect(cb(job.ActionAllocate()))),
			hsm.State("inner", hsm.Entry(cb(job.ActionEnterInner())),
				hsm.Initial(hsm.Target("review"), hsm.Effect(cb(job.ActionPrepare()))),
				hsm.State("review", hsm.Entry(cb(job.ActionEnterReview())),
					hsm.Transition(hsm.On("exit"), hsm.Target("../../../idle"))))))
	sm := hsm.Started(t.Context(), &application{}, &model)
	t.Cleanup(func() { <-hsm.Stop(context.Background(), sm) })
	return sm
}

func TestEntryAndRestore(t *testing.T) {
	fresh := []job.Action{job.ActionEnterJob(), job.ActionAllocate(), job.ActionEnterInner(), job.ActionPrepare(), job.ActionEnterReview()}
	for _, route := range []struct {
		name  string
		event job.Event
		want  []job.Action
	}{
		{"fresh", job.EventFresh(), fresh},
		{"nested", job.EventNested(), []job.Action{job.ActionEnterJob(), job.ActionEnterInner(), job.ActionPrepare(), job.ActionEnterReview()}},
		{"direct", job.EventDirect(), []job.Action{job.ActionEnterJob(), job.ActionEnterInner(), job.ActionEnterReview()}},
	} {
		t.Run(route.name, func(t *testing.T) {
			var observed []job.Action
			upstream := stateforward(t, &observed)
			state, actions := job.Start()
			checkReview := func(want []job.Action) {
				t.Helper()
				if upstream.State() != "/Ship/job/inner/review" || !job.InState(state, job.NodeReview()) ||
					!slices.Equal(observed, want) || !slices.Equal(actions, observed) {
					t.Fatalf("Stateforward %v %v, generated %v %v, want review %v", upstream.State(), observed, state, actions, want)
				}
			}
			checkReview(fresh)
			observed = nil
			if err := <-hsm.Dispatch(t.Context(), upstream, hsm.Event{Name: "exit"}); err != nil {
				t.Fatal(err)
			}
			state, actions = job.Step(state, job.EventExit())
			if upstream.State() != "/Ship/idle" || !job.InState(state, job.NodeIdle()) || len(actions) != 0 || len(observed) != 0 {
				t.Fatalf("exit: Stateforward %v %v, generated %v %v", upstream.State(), observed, state, actions)
			}
			if err := <-hsm.Dispatch(t.Context(), upstream, hsm.Event{Name: route.name}); err != nil {
				t.Fatal(err)
			}
			state, actions = job.Step(state, route.event)
			checkReview(route.want)

			// Persist the control state after processing actions. The replacement worker
			// resumes it and receives a duplicate route while the job is already active.
			saved, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			var restored job.State
			if err := json.Unmarshal(saved, &restored); err != nil {
				t.Fatal(err)
			}
			next, pending := job.Step(restored, route.event)
			if restored != state || next != restored || job.Enabled(restored, route.event) || len(pending) != 0 {
				t.Fatalf("restoring review and dispatching %s again: %v -> %v, actions %v", route.name, restored, next, pending)
			}
		})
	}
}
