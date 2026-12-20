package gotable

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Obligation reports the oldest outstanding trigger for one progress
// rule. Remaining counts additional handled steps when Bounded is true.
type Obligation struct {
	Pending   bool `json:"pending"`
	Bounded   bool `json:"bounded"`
	Remaining uint `json:"remaining"`
}

type progressSnapshot struct {
	Model  string       `json:"model"`
	State  string       `json:"state"`
	Status []Obligation `json:"status"`
}

// ProgressMonitor checks observed decisions and tracks outstanding work.
// It is independent of safety checkpoints so older safety flags stay usable.
type ProgressMonitor struct {
	machine *Machine[string, string, string]
	table   Table[string, string, string]
	saved   progressSnapshot
}

func newProgress(declaration string) (*ProgressMonitor, error) {
	t, err := Read(strings.NewReader(declaration))
	if err != nil {
		return nil, err
	}
	if len(t.Progress) == 0 {
		return nil, fmt.Errorf("expected a progress rule")
	}
	if _, err = t.Check(); err != nil {
		return nil, err
	}
	machine, err := t.Compile()
	if err != nil {
		return nil, err
	}
	saved := progressSnapshot{digest([]byte(declaration)), t.Initial, make([]Obligation, len(t.Progress))}
	for i, p := range t.Progress {
		saved.Status[i] = startObligation(p, p.Trigger == nil && !slices.Contains(p.Goals, t.Initial))
	}
	return &ProgressMonitor{machine, t, saved}, nil
}

func startObligation(p ProgressRule, pending bool) Obligation {
	o := Obligation{Pending: pending, Bounded: p.Bound != nil}
	if o.Pending && o.Bounded {
		o.Remaining = *p.Bound
	}
	return o
}

// StartProgressMonitor validates the observed initialization.
func StartProgressMonitor(declaration, state string, actions []string) (*ProgressMonitor, error) {
	m, err := newProgress(declaration)
	if err != nil {
		return nil, err
	}
	if state != m.saved.State || !slices.Equal(actions, m.table.Startup) {
		return nil, ErrDiverged
	}
	return m, nil
}

// Status returns a copy in declaration order.
func (m *ProgressMonitor) Status() []Obligation { return slices.Clone(m.saved.Status) }

// Observe counts handled steps only. A goal clears all outstanding requests
// for its rule. Repeating a trigger never extends the earliest deadline.
func (m *ProgressMonitor) Observe(o Observation) error {
	return m.ObserveDecision(ObservedDecision{Observation: o})
}

// ObserveDecision checks the business reply before advancing this monitor.
func (m *ProgressMonitor) ObserveDecision(d ObservedDecision) error {
	o := d.Observation
	if err := m.machine.checkReply(m.saved.State, o.Event, d.Result); err != nil {
		return err
	}
	s, a, ok := m.machine.Step(m.saved.State, o.Event)
	if !slices.Contains(m.table.Events, o.Event) || o.Handled != ok || o.State != s || !slices.Equal(o.Actions, a) {
		return fmt.Errorf("%w on %q", ErrDiverged, o.Event)
	}
	if !ok {
		return nil
	}
	updateObligations(m.table.Progress, m.saved.Status, o, d.Result)
	m.saved.State = s
	return nil
}

func updateObligations(rules []ProgressRule, statuses []Obligation, o Observation, result string) {
	s := o.State
	for i, p := range rules {
		status := statuses[i]
		switch {
		case slices.Contains(p.Goals, s):
			status = startObligation(p, false)
		case status.Pending:
			if status.Bounded && status.Remaining > 0 {
				status.Remaining--
			}
		case p.accepts(o.Event, result):
			status = startObligation(p, true)
		}
		statuses[i] = status
	}
}

// Replay retains the last matching prefix when an observation diverges.
func (m *ProgressMonitor) Replay(os []Observation) error {
	return replayStream(os, m.Observe)
}

type progressEnvelope struct {
	Version  int              `json:"version"`
	Data     progressSnapshot `json:"data"`
	Checksum string           `json:"checksum"`
}

func (s progressSnapshot) checksum() string {
	b, _ := json.Marshal(s)
	return digest(b)
}

// Checkpoint serializes budgets and control together for trusted storage.
func (m *ProgressMonitor) Checkpoint() ([]byte, error) {
	return json.Marshal(progressEnvelope{1, m.saved, m.saved.checksum()})
}

func (m *ProgressMonitor) valid(s progressSnapshot) bool {
	if s.Model != m.saved.Model || !slices.Contains(m.table.States, s.State) || len(s.Status) != len(m.table.Progress) {
		return false
	}
	for i, o := range s.Status {
		p := m.table.Progress[i]
		if o.Bounded != (p.Bound != nil) || o.Pending && slices.Contains(p.Goals, s.State) {
			return false
		}
		if !o.Pending || !o.Bounded {
			if o.Remaining != 0 {
				return false
			}
		} else if o.Remaining == 0 || o.Remaining > *p.Bound {
			return false
		}
	}
	return true
}

// RestoreProgressMonitor resumes the same declaration without charging a step.
func RestoreProgressMonitor(declaration string, raw []byte) (*ProgressMonitor, error) {
	var env progressEnvelope
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&env) != nil || d.Decode(new(any)) != io.EOF || env.Version != 1 || env.Checksum != env.Data.checksum() {
		return nil, ErrCheckpoint
	}
	m, err := newProgress(declaration)
	if err != nil {
		return nil, err
	}
	if !m.valid(env.Data) {
		return nil, ErrCheckpoint
	}
	m.saved = env.Data
	return m, nil
}

const progressConstructors = `
func NewProgressMonitor(state string,actions []string)(*gotable.ProgressMonitor,error){
 return gotable.StartProgressMonitor(declaration,state,actions)
}
func MigrateProgressMonitor(previous string,data []byte)(*gotable.ProgressMonitor,error){
 return gotable.MigrateProgressMonitor(previous,declaration,data)
}
func ResumeProgressMonitor(data []byte)(*gotable.ProgressMonitor,error){
 return gotable.RestoreProgressMonitor(declaration,data)
}
`
