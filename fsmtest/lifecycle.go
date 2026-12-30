package fsmtest

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
)

// LifecycleSpec is a checked v5 chart executor suite. A separate type keeps
// a caller from inadvertently skipping creation or read-only restores.
type LifecycleSpec struct{ spec *Spec }

// TestedCommands counts only the tested suffix, excluding setup and opens.
func (s *LifecycleSpec) TestedCommands() int { return s.spec.commands }

// ParseLifecycle requires a complete v5 export with explicit startup actions
// and a restore at every event boundary, including before the first event.
// Use the original checked export. Structural checks cannot authenticate it.
func ParseLifecycle(data []byte, machine, initial string, events ...string) (*LifecycleSpec, error) {
	var file struct {
		flatFile
		Restore string
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("fsmtest: %w", err)
	}
	if file.Schema != "lean-go-fsm/fixtures/v5" || file.Restore != "everyBoundary" ||
		file.Startup == nil || slices.Contains(file.Startup, "") ||
		(file.TestedCommands != 1 && file.TestedCommands != 2) {
		return nil, fmt.Errorf("fsmtest: expected v5 lifecycle fixtures with startup, restore at every boundary and one or two tested commands")
	}
	s, err := file.validate(machine, initial, events, file.TestedCommands, false)
	if err != nil {
		return nil, err
	}
	s.startup = file.Startup
	return &LifecycleSpec{spec: s}, nil
}

// LifecycleAdapter opens the same durable instance repeatedly. The first
// Open creates it. Each later Open must reload from storage and report a
// read-only rollback. State reads the entire stored configuration. Send uses
// the reopened instance. Report calls and durable writes for this attempt only.
type LifecycleAdapter struct {
	Open  func(id string) (created bool, execution Execution, err error)
	State func() (string, error)
	Send  func(id, event string) (handled bool, execution Execution, err error)
}

// Open has no input event. ParseLifecycle rejects empty event names.
func (h LifecycleAdapter) dispatch(id, event string) (bool, string, Execution, error) {
	if event == "" {
		created, got, err := h.Open(id)
		return created, "", got, err
	}
	handled, got, err := h.Send(id, event)
	return handled, "", got, err
}

// ReplayLifecycle checks creation, restores and every dispatch, including
// setup and refusals, with one attempt per operation. Supply an empty store
// per case. Bind expected actions independently of actual calls. Creation
// uses id "create" and an empty event. Event IDs start at "1". Restore IDs
// count preceding events, starting at "restore-0".
func ReplayLifecycle(spec *LifecycleSpec, bind func(id, event, action string) ExecutionStep, newHandler func() LifecycleAdapter) error {
	if spec == nil || spec.spec == nil || bind == nil || newHandler == nil {
		return fmt.Errorf("fsmtest: expected a parsed lifecycle spec, action binding and handler factory")
	}
	for i, trace := range spec.spec.traces {
		if err := newHandler().replayCase(spec.spec, trace, bind); err != nil {
			return fmt.Errorf("case %d %w", i+1, err)
		}
	}
	return nil
}

func (h LifecycleAdapter) replayCase(s *Spec, trace []row, bind func(id, event, action string) ExecutionStep) error {
	if h.Open == nil || h.State == nil || h.Send == nil {
		return fmt.Errorf("missing lifecycle callback")
	}
	exec := OutcomeExecutionAdapter{State: h.State, Send: h.dispatch}
	create := row{Enabled: new(true), Target: s.initial, Actions: s.startup}
	if err := exec.execute("create", create, false, bind); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	for j := range len(trace) + 1 {
		state := s.initial
		if j > 0 {
			r := trace[j-1]
			if err := exec.execute(strconv.Itoa(j), r, false, bind); err != nil {
				return fmt.Errorf("step %d %s/%s: %w", j, r.Source, r.Event, err)
			}
			state = r.Target
		}
		restore := row{Enabled: new(false), Target: state}
		if err := exec.execute("restore-"+strconv.Itoa(j), restore, false, bind); err != nil {
			return fmt.Errorf("restore at boundary %d: %w", j, err)
		}
	}
	return nil
}
