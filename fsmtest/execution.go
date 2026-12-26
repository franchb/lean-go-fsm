package fsmtest

import (
	"fmt"
	"slices"
	"strconv"
)

// ExecutionPhase identifies a method call or the transaction outcome observed
// between the local and external parts of one attempt.
type ExecutionPhase string

const (
	Transactional   ExecutionPhase = "transactional"
	AfterCommitCall ExecutionPhase = "afterCommit"
	Committed       ExecutionPhase = "committed"
	RolledBack      ExecutionPhase = "rolledBack"
	Indeterminate   ExecutionPhase = "indeterminate"
)

// ExecutionStep records entry into an actual handler, including a failing call.
// Keep method names and arguments empty for transaction outcomes.
type ExecutionStep struct {
	Phase  ExecutionPhase
	Action string
	Args   []string
}

// Execution describes one command. Each attempt is a chronological log of
// calls and its transaction outcome. Read Committed independently from durable
// storage as the ordered local actions added by this command across all attempts.
type Execution struct {
	Attempts  [][]ExecutionStep
	Committed []string
}

// CheckExecution compares attempts, then the durable effects. Use explicit
// expectations for faults, transaction retries and recovery. For example, a
// RecoveryAdapter can check the interrupted call after reopening the store,
// then check Retry separately under the same command ID.
func CheckExecution(id string, want, got Execution) error {
	if id == "" || len(want.Attempts) == 0 || slices.Contains(want.Committed, "") {
		return fmt.Errorf("fsmtest: expected a command ID, attempts and nonempty action names")
	}
	for i, steps := range want.Attempts {
		if err := validateAttempt(steps, i == len(want.Attempts)-1); err != nil {
			return fmt.Errorf("command %q attempt %d: invalid expectation: %w", id, i+1, err)
		}
		if i >= len(got.Attempts) {
			return fmt.Errorf("command %q attempt %d phase %s occurrence 1: missing attempt", id, i+1, steps[0].Phase)
		}
		if err := compareSteps(steps, got.Attempts[i]); err != nil {
			return fmt.Errorf("command %q attempt %d %w", id, i+1, err)
		}
	}
	n := len(want.Attempts)
	if len(got.Attempts) > n {
		return fmt.Errorf("command %q attempt %d phase begin occurrence 1: unexpected attempt", id, n+1)
	}
	for i := range max(len(want.Committed), len(got.Committed)) {
		if i >= len(want.Committed) || i >= len(got.Committed) || got.Committed[i] != want.Committed[i] {
			return fmt.Errorf("command %q attempt %d phase durable occurrence %d: got %q, want %q", id, n, i+1, got.Committed, want.Committed)
		}
	}
	return nil
}

func (s ExecutionStep) isCall(phase ExecutionPhase) bool {
	return s.Phase == phase && s.Action != ""
}

func validateAttempt(steps []ExecutionStep, final bool) error {
	for len(steps) > 0 && steps[0].isCall(Transactional) {
		steps = steps[1:]
	}
	if len(steps) == 0 || steps[0].Action != "" || len(steps[0].Args) > 0 {
		return fmt.Errorf("expected a transaction outcome after local calls")
	}
	outcome := steps[0].Phase
	if !final && outcome != RolledBack {
		return fmt.Errorf("expected rollback before a new attempt")
	}
	switch outcome {
	case Committed:
		for _, step := range steps[1:] {
			if !step.isCall(AfterCommitCall) {
				return fmt.Errorf("only provider calls can follow a commit")
			}
		}
	case RolledBack, Indeterminate:
		if len(steps) > 1 {
			return fmt.Errorf("unexpected step after %s", outcome)
		}
	default:
		return fmt.Errorf("unknown transaction outcome %q", outcome)
	}
	return nil
}

func compareSteps(want, got []ExecutionStep) error {
	counts := make(map[ExecutionPhase]int)
	for i := range max(len(want), len(got)) {
		var w, g ExecutionStep
		if i < len(want) {
			w = want[i]
		}
		if i < len(got) {
			g = got[i]
		}
		phase := w.Phase
		// Attribute an extra call at the commit boundary to the method's phase.
		if i >= len(want) || w.Action == "" && g.Action != "" {
			phase = g.Phase
		}
		counts[phase]++
		if i >= len(want) || i >= len(got) || w.Phase != g.Phase || w.Action != g.Action || !slices.Equal(w.Args, g.Args) {
			return fmt.Errorf("phase %s occurrence %d: got %+q, want %+q", phase, counts[phase], g, w)
		}
	}
	return nil
}

// ExecutionAdapter connects a fresh handler to one v2/v3 case. State reads
// the store. Send reports whether the command was handled and the observations
// collected by the methods, transaction runner and durable store for that call.
type ExecutionAdapter struct {
	State func() (string, error)
	Send  func(id, event string) (bool, Execution, error)
}

// ReplayExecutions checks every fixture command, including setup, with one
// transaction attempt per command. Disabled commands roll back and handled no-ops commit.
// Bind each fixture action independently to its expected method, phase and
// arguments. Return an empty step for an unmapped action.
func ReplayExecutions(spec *Spec, bind func(id, event, action string) ExecutionStep, newHandler func() ExecutionAdapter) error {
	if newHandler == nil {
		return fmt.Errorf("fsmtest: missing handler factory")
	}
	return replayExecutions(spec, bind, func() OutcomeExecutionAdapter {
		h := newHandler()
		if h.Send == nil {
			return OutcomeExecutionAdapter{}
		}
		return OutcomeExecutionAdapter{State: h.State, Send: func(id, event string) (bool, string, Execution, error) {
			handled, got, err := h.Send(id, event)
			return handled, "", got, err
		}}
	})
}

// OutcomeExecutionAdapter observes a single execution of each v4 command.
// State reads the store. Send reports the handling decision, symbolic reply
// (empty when disabled), actual calls and durable effects, and any error.
type OutcomeExecutionAdapter struct {
	State func() (string, error)
	Send  func(id, event string) (handled bool, result string, execution Execution, err error)
}

// ReplayOutcomeExecutions checks single commands or ordered pairs and all
// setup steps. Each case uses a fresh handler. As in ReplayExecutions, bind
// maps each fixture action to an expected call independently of the handler.
// A handled business refusal commits. A disabled command rolls back. An error
// stops replay even if the store committed. This replay excludes startup actions.
func ReplayOutcomeExecutions(spec *OutcomeSpec, bind func(id, event, action string) ExecutionStep, newHandler func() OutcomeExecutionAdapter) error {
	if spec == nil || spec.spec == nil || !spec.spec.outcomes {
		return fmt.Errorf("fsmtest: expected a parsed outcome spec")
	}
	if len(spec.spec.startup) != 0 {
		return fmt.Errorf("fsmtest: execution replay does not support startup actions")
	}
	return replayExecutions(spec.spec, bind, newHandler)
}

func replayExecutions(spec *Spec, bind func(id, event, action string) ExecutionStep, newHandler func() OutcomeExecutionAdapter) error {
	if spec == nil || len(spec.traces) == 0 || bind == nil || newHandler == nil {
		return fmt.Errorf("fsmtest: expected a parsed spec, action binding and handler factory")
	}
	for i, trace := range spec.traces {
		h := newHandler()
		if h.State == nil || h.Send == nil {
			return fmt.Errorf("case %d: missing execution callback", i+1)
		}
		if err := h.checkState(spec.initial); err != nil {
			return fmt.Errorf("case %d initial: %w", i+1, err)
		}
		for j, r := range trace {
			id := strconv.Itoa(j + 1)
			if err := h.execute(id, r, spec.outcomes, bind); err != nil {
				return fmt.Errorf("case %d step %d %s/%s: %w", i+1, j+1, r.Source, r.Event, err)
			}
		}
	}
	return nil
}

func (h OutcomeExecutionAdapter) checkState(want string) error {
	state, err := h.State()
	switch {
	case err != nil:
		return fmt.Errorf("observe state: %w", err)
	case state == "":
		return fmt.Errorf("missing stored state, want %q", want)
	case state != want:
		return fmt.Errorf("state %q, want %q", state, want)
	}
	return nil
}

func (h OutcomeExecutionAdapter) execute(id string, r row, outcomes bool, bind func(id, event, action string) ExecutionStep) error {
	want, err := expectedExecution(id, r, bind)
	if err != nil {
		return err
	}
	handled, result, got, err := h.Send(id, r.Event)
	if err != nil {
		return fmt.Errorf("command %q: %w", id, err)
	}
	if outcomes && result != *r.Result {
		return fmt.Errorf("command %q: result=%q, want %q", id, result, *r.Result)
	}
	if err := CheckExecution(id, want, got); err != nil {
		return err
	}
	if handled != *r.Enabled {
		return fmt.Errorf("command %q: accepted=%t, want %t", id, handled, *r.Enabled)
	}
	return h.checkState(r.Target)
}

func expectedExecution(id string, r row, bind func(id, event, action string) ExecutionStep) (Execution, error) {
	if !*r.Enabled {
		return Execution{Attempts: [][]ExecutionStep{{{Phase: RolledBack}}}}, nil
	}
	var steps []ExecutionStep
	var durable []string
	for _, action := range r.Actions {
		step := bind(id, r.Event, action)
		if step.Action == "" || step.Phase != Transactional && step.Phase != AfterCommitCall {
			return Execution{}, fmt.Errorf("command %q: missing method or phase for %q", id, action)
		}
		step.Args = slices.Clone(step.Args)
		if step.Phase == Transactional {
			if len(durable) != len(steps) {
				return Execution{}, fmt.Errorf("command %q: local action %q follows a provider call", id, action)
			}
			durable = append(durable, step.Action)
		}
		steps = append(steps, step)
	}
	steps = slices.Insert(steps, len(durable), ExecutionStep{Phase: Committed})
	return Execution{Attempts: [][]ExecutionStep{steps}, Committed: durable}, nil
}
