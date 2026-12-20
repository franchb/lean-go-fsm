package fsmtest

import (
	"fmt"
	"slices"
	"strconv"
	"testing"
)

// Observation contains the current state and the cumulative, ordered action
// log for this instance, including any actions before a restart.
type Observation struct {
	State   string
	Actions []string
}

// Adapter connects a test to one fresh instance. Send returns whether the
// command was accepted. A normal refusal is (false, nil). For concurrency
// tests Send must be safe for two callers and must not call testing.T.Fatal.
// Restart must reopen the same instance when RestartAndRetry is selected.
type Adapter struct {
	Send    func(id, event string) (bool, error)
	Observe func() (Observation, error)
	Restart func() error
}

// Option selects a family of cases. Options may be combined.
type Option uint8

const (
	handled Option = 1 << iota
	refused
	retry
	concurrent
)

// AllTransitions selects every handled endpoint, including silent loops.
func AllTransitions() Option { return handled }

// RefusedCommands selects every refused endpoint.
func RefusedCommands() Option { return refused }

// RestartAndRetry repeats every final command with the same ID after restart.
func RestartAndRetry() Option { return retry }

// ConcurrentCommands starts two commands with distinct IDs from every
// reachable state for every ordered event pair and checks serial outcomes.
func ConcurrentCommands() Option { return concurrent }

// Replay runs every complete v2 case or ordered v3 pair sequentially,
// including the setup prefix, returning the first mismatch.
func Replay(spec *Spec, newHandler func() Adapter) error {
	if spec == nil || len(spec.traces) == 0 || newHandler == nil {
		return fmt.Errorf("fsmtest: expected a parsed spec and handler factory")
	}
	for i, trace := range spec.traces {
		if err := spec.replay(newHandler(), trace, "", false); err != nil {
			return fmt.Errorf("case %d: %w", i+1, err)
		}
	}
	return nil
}

// Check runs a named subtest per selected case. By default it checks both
// handled and refused commands. Use t.Cleanup in newHandler to release resources.
func Check(t *testing.T, spec *Spec, newHandler func(*testing.T) Adapter, options ...Option) {
	t.Helper()
	if spec == nil || len(spec.traces) == 0 || newHandler == nil {
		t.Fatal("fsmtest: expected a parsed spec and handler factory")
	}
	var modes Option
	if len(options) == 0 {
		modes = handled | refused
	}
	for _, opt := range options {
		if opt == 0 || opt & ^(handled|refused|retry|concurrent) != 0 {
			t.Fatalf("fsmtest: invalid option %d", opt)
		}
		modes |= opt
	}
	spec.scenarios(modes, func(name string, trace []row, second string, restart bool) {
		t.Run(name, func(t *testing.T) {
			if err := spec.replay(newHandler(t), trace, second, restart); err != nil {
				t.Fatal(err)
			}
		})
	})
}

// Select a pair once if either tested command matches. Setup does not
// contribute to selection. The final matching row names the subtest.
func (s *Spec) selectedKind(trace []row, modes Option) string {
	for i := len(trace) - 1; i >= len(trace)-s.commands; i-- {
		if *trace[i].Enabled {
			if modes&handled != 0 {
				return "handled"
			}
		} else if modes&refused != 0 {
			return "refused"
		}
	}
	return ""
}

func (s *Spec) scenarios(modes Option, run func(string, []row, string, bool)) {
	for _, trace := range s.traces {
		name := s.endpoint(trace).String()
		if kind := s.selectedKind(trace, modes); kind != "" {
			run(kind+"/"+name, trace, "", false)
		}
		if modes&retry != 0 {
			run("retry/"+name, trace, "", true)
		}
		if modes&concurrent != 0 {
			s.concurrentCases(name, trace, run)
		}
	}
}

func (want Observation) compare(h Adapter) error {
	got, err := h.Observe()
	if err != nil {
		return fmt.Errorf("observe: %w", err)
	}
	if got.State != want.State || !slices.Equal(got.Actions, want.Actions) {
		return fmt.Errorf("got %s with %v, want %s with %v", got.State, got.Actions, want.State, want.Actions)
	}
	return nil
}

func send(h Adapter, id string, r row, want Observation) error {
	ok, err := h.Send(id, r.Event)
	if err != nil {
		return err
	}
	if ok != *r.Enabled {
		return fmt.Errorf("accepted=%t, want %t", ok, *r.Enabled)
	}
	return want.compare(h)
}

func (s *Spec) replay(h Adapter, trace []row, second string, restart bool) error {
	if h.Send == nil || h.Observe == nil || (restart && h.Restart == nil) {
		return fmt.Errorf("fsmtest: missing adapter callback")
	}
	want := Observation{State: s.initial, Actions: slices.Clone(s.startup)}
	if err := want.compare(h); err != nil {
		return fmt.Errorf("initial: %w", err)
	}
	for i, r := range trace {
		final := i == len(trace)-1
		if final && second != "" {
			return s.race(h, want, r.Event, second)
		}
		id := strconv.Itoa(i + 1)
		want.State = r.Target
		want.Actions = append(want.Actions, r.Actions...)
		if err := send(h, id, r, want); err != nil {
			return fmt.Errorf("step %d %s/%s: %w", i+1, r.Source, r.Event, err)
		}
		if final && restart {
			return want.retry(h, id, r)
		}
	}
	return nil
}

func (want Observation) retry(h Adapter, id string, r row) error {
	if err := h.Restart(); err != nil {
		return fmt.Errorf("restart: %w", err)
	}
	if err := want.compare(h); err != nil {
		return fmt.Errorf("after restart: %w", err)
	}
	if err := send(h, id, r, want); err != nil {
		return fmt.Errorf("retry %s: %w", id, err)
	}
	return nil
}
