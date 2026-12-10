package consumer_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/deploy"
	model "github.com/franchb/lean-go-fsm/examples/deploy/machine"
	"github.com/franchb/lean-go-fsm/runner"
	"github.com/looplab/fsm"
)

// outboxEntry is a durable effect written in the same save as the session.
type outboxEntry struct {
	Action  string `json:"action"`
	Attempt uint64 `json:"attempt"`
}

func entry(kind model.Action, attempt uint64) outboxEntry {
	return outboxEntry{kind.String(), attempt}
}

// deployStore persists the session and appends effects before the runner commits.
type deployStore struct{ dir string }

func (s deployStore) save(_ deploy.Session, _ model.Input, next deploy.Session, effects []model.Effect) error {
	out, err := os.OpenFile(filepath.Join(s.dir, "outbox.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	for _, e := range effects {
		if err := enc.Encode(entry(e.Kind, e.Attempt)); err != nil {
			return errors.Join(err, out.Close())
		}
	}
	if err := out.Close(); err != nil {
		return err
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.dir, "session.json"), data, 0600)
}

func (s deployStore) open(t *testing.T) *runner.Runner[deploy.Session, model.Input, model.Effect] {
	t.Helper()
	session := deploy.New()
	data, err := os.ReadFile(filepath.Join(s.dir, "session.json"))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		t.Fatal(err)
	default:
		if err := json.Unmarshal(data, &session); err != nil {
			t.Fatal(err)
		}
	}
	return runner.New(session, deploy.Step, s.save)
}

func (s deployStore) outbox(t *testing.T) []outboxEntry {
	t.Helper()
	f, err := os.Open(filepath.Join(s.dir, "outbox.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var entries []outboxEntry
	for lines := bufio.NewScanner(f); lines.Scan(); {
		var e outboxEntry
		if err := json.Unmarshal(lines.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, e)
	}
	return entries
}

// dispatch checks the explained reason before applying the command through the runner.
func dispatch(t *testing.T, r *runner.Runner[deploy.Session, model.Input, model.Effect], input model.Input,
	reason model.RejectionReason, want ...model.Effect) {
	t.Helper()
	before := r.State()
	x := before.Explain(input)
	effects, err := r.Dispatch(input)
	if err != nil {
		t.Fatal(err)
	}
	if x.Reason != reason || !slices.Equal(effects, want) || !slices.Equal(x.Effects, want) ||
		r.State() != (deploy.Session{State: x.State, Data: x.Data}) {
		t.Fatalf("%v from %+v: reason %v, effects %v, state %+v; want %v, %v", input, before, x.Reason, effects, r.State(), reason, want)
	}
	if x.Reason != model.RejectionReasonNone() && r.State() != before {
		t.Fatalf("rejected %v changed %+v to %+v", input, before, r.State())
	}
}

func effect(kind model.Action, attempt uint64) model.Effect {
	return model.Effect{Kind: kind, Attempt: attempt}
}

const deployRestart = "LEAN_GO_FSM_TEST_DEPLOY_RESTART"

// holdThenRestart persists a pending hold and continues in a fresh process.
func holdThenRestart(t *testing.T, test string) deployStore {
	t.Helper()
	store := deployStore{t.TempDir()}
	r := store.open(t)
	dispatch(t, r, model.InputPromote(), model.RejectionReasonNone(), effect(model.ActionRequestApproval(), 1))
	if token, held := r.State().Held(); r.State().State != model.StateStaged() || !held || token != 1 {
		t.Fatalf("hold left %+v", r.State())
	}
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+test+"$")
	child.Env = append(os.Environ(), deployRestart+"="+store.dir)
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("restarted deployment service: %v\n%s", err, out)
	}
	return store
}

// restoredHold reopens the store in the child process and checks that competing
// commands are busy while the approval is still pending.
func restoredHold(t *testing.T, dir string) *runner.Runner[deploy.Session, model.Input, model.Effect] {
	t.Helper()
	r := deployStore{dir}.open(t)
	if token, held := r.State().Held(); r.State().State != model.StateStaged() || !held || token != 1 {
		t.Fatalf("restored %+v, want a Staged hold with token 1", r.State())
	}
	dispatch(t, r, model.InputRetire(), model.RejectionReasonBusy())
	dispatch(t, r, model.InputPromote(), model.RejectionReasonBusy())
	dispatch(t, r, model.InputApprove(2), model.RejectionReasonStaleToken())
	return r
}

func TestDeploymentCommitsHeldReleaseOnceAfterRestart(t *testing.T) {
	if dir := os.Getenv(deployRestart); dir != "" {
		r := restoredHold(t, dir)
		dispatch(t, r, model.InputApprove(1), model.RejectionReasonNone(), effect(model.ActionRelease(), 1))
		dispatch(t, r, model.InputApprove(1), model.RejectionReasonUnavailable())
		return
	}
	store := holdThenRestart(t, "TestDeploymentCommitsHeldReleaseOnceAfterRestart")
	r := store.open(t)
	if r.State() != (deploy.Session{State: model.StateLive(), Data: model.Data{Attempt: 1}}) {
		t.Fatalf("after commit restored %+v", r.State())
	}
	dispatch(t, r, model.InputApprove(1), model.RejectionReasonUnavailable())
	want := []outboxEntry{entry(model.ActionRequestApproval(), 1), entry(model.ActionRelease(), 1)}
	if got := store.outbox(t); !slices.Equal(got, want) {
		t.Fatalf("outbox = %v, want %v", got, want)
	}
}

func TestDeploymentRejectsLateApprovalAfterCancel(t *testing.T) {
	if dir := os.Getenv(deployRestart); dir != "" {
		r := restoredHold(t, dir)
		dispatch(t, r, model.InputCancel(1), model.RejectionReasonNone(), effect(model.ActionWithdraw(), 1))
		dispatch(t, r, model.InputApprove(1), model.RejectionReasonNotHeld())
		return
	}
	store := holdThenRestart(t, "TestDeploymentRejectsLateApprovalAfterCancel")
	r := store.open(t)
	if r.State() != (deploy.Session{State: model.StateStaged(), Data: model.Data{Attempt: 1}}) {
		t.Fatalf("after cancel restored %+v", r.State())
	}
	dispatch(t, r, model.InputApprove(1), model.RejectionReasonNotHeld())
	dispatch(t, r, model.InputPromote(), model.RejectionReasonNone(), effect(model.ActionRequestApproval(), 2))
	dispatch(t, r, model.InputApprove(1), model.RejectionReasonStaleToken())
	dispatch(t, r, model.InputCancel(1), model.RejectionReasonStaleToken())
	dispatch(t, r, model.InputApprove(2), model.RejectionReasonNone(), effect(model.ActionRelease(), 2))
	want := []outboxEntry{
		entry(model.ActionRequestApproval(), 1), entry(model.ActionWithdraw(), 1),
		entry(model.ActionRequestApproval(), 2), entry(model.ActionRelease(), 2),
	}
	if got := store.outbox(t); !slices.Equal(got, want) {
		t.Fatalf("outbox = %v, want %v", got, want)
	}
}

// holdStep is one observable step: the state afterwards, the effects emitted and
// whether the command was held, rejected as busy, committed or rejected otherwise.
type holdStep struct {
	State, Outcome string
	Effects        []string
}

func equalSteps(a, b holdStep) bool {
	return a.State == b.State && a.Outcome == b.Outcome && slices.Equal(a.Effects, b.Effects)
}

// TestHoldMatchesLooplabAsyncTransition compares an in-memory hold and completion
// with looplab's leave callback that calls Async and a later Transition.
func TestHoldMatchesLooplabAsyncTransition(t *testing.T) {
	var emitted []string
	upstream := fsm.NewFSM("Staged", fsm.Events{
		{Name: "promote", Src: []string{"Staged"}, Dst: "Live"},
		{Name: "retire", Src: []string{"Staged"}, Dst: "Retired"},
	}, fsm.Callbacks{
		"leave_Staged": func(_ context.Context, e *fsm.Event) {
			if e.Event == "promote" {
				emitted = append(emitted, "RequestApproval")
				e.Async()
			}
		},
		"enter_Live": func(context.Context, *fsm.Event) { emitted = append(emitted, "Release") },
	})
	observe := func(err error) holdStep {
		outcome := "rejected"
		var async fsm.AsyncError
		var busy fsm.InTransitionError
		switch {
		case err == nil:
			outcome = "committed"
		case errors.As(err, &async):
			outcome = "held"
		case errors.As(err, &busy):
			outcome = "busy"
		}
		step := holdStep{upstream.Current(), outcome, emitted}
		emitted = nil
		return step
	}
	ctx := t.Context()
	want := []holdStep{
		observe(upstream.Event(ctx, "promote")),
		observe(upstream.Event(ctx, "retire")),
		observe(upstream.Event(ctx, "promote")),
		observe(upstream.Transition()),
		observe(upstream.Transition()),
	}

	session := deploy.New()
	var got []holdStep
	for _, input := range []model.Input{model.InputPromote(), model.InputRetire(), model.InputPromote(), model.InputApprove(1), model.InputApprove(1)} {
		x := session.Explain(input)
		outcome := "rejected"
		switch {
		case x.Reason == model.RejectionReasonBusy():
			outcome = "busy"
		case !x.Accepted():
		case input == model.InputPromote():
			outcome = "held"
		default:
			outcome = "committed"
		}
		next, effects := deploy.Step(session, input)
		var names []string
		for _, e := range effects {
			names = append(names, e.Kind.String()[len("Deploy.Action."):])
		}
		session = next
		got = append(got, holdStep{next.State.String()[len("Deploy.State."):], outcome, names})
	}
	if !slices.EqualFunc(got, want, equalSteps) {
		t.Fatalf("generated hold = %+v\nlooplab        = %+v", got, want)
	}
}
