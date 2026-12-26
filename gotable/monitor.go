package gotable

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"go/token"
	"io"
	"slices"
)

// Observation uses declaration labels and the actions actually emitted.
type Observation struct {
	Event   string   `json:"event"`
	Handled bool     `json:"handled"`
	State   string   `json:"state"`
	Actions []string `json:"actions"`
}

var (
	ErrDiverged   = errors.New("dispatch disagrees with model")
	ErrProperty   = errors.New("observed safety property failed")
	ErrCheckpoint = errors.New("invalid monitor checkpoint")
)

// Monitor follows one ordered stream. Callers serialize observations and
// persist the checkpoint together with the corresponding application state.
type Monitor struct {
	model        *Machine[string, string, string]
	events       []string
	certificates []Certificate
	saved        monitorState
}

type monitorState struct {
	Model string `json:"model"`
	State string `json:"state"`
	Flags []bool `json:"flags"`
}

type snapshot struct {
	Version int          `json:"version"`
	Data    monitorState `json:"data"`
	Digest  string       `json:"digest"`
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func prepareMonitor(declaration string) (*Monitor, error) {
	t, err := Read(bytes.NewBufferString(declaration))
	if err != nil {
		return nil, err
	}
	certs, err := t.Check()
	if err != nil {
		return nil, err
	}
	if len(certs) == 0 {
		return nil, fmt.Errorf("expected at least one safety property")
	}
	machine, err := t.Compile()
	if err != nil {
		return nil, err
	}
	saved := monitorState{Model: digest([]byte(declaration)), State: t.Initial, Flags: make([]bool, len(certs))}
	for i, c := range certs {
		saved.Flags[i], _ = advance(c.Rule, false, "", t.Startup)
	}
	return &Monitor{machine, t.Events, certs, saved}, nil
}

// StartMonitor checks observed startup against a frozen Write document.
func StartMonitor(declaration, state string, actions []string) (*Monitor, error) {
	m, err := prepareMonitor(declaration)
	if err != nil {
		return nil, err
	}
	initial, startup := m.model.Start()
	if initial != state || !slices.Equal(actions, startup) {
		return nil, fmt.Errorf("%w at startup", ErrDiverged)
	}
	return m, nil
}

// Observe checks one input. Failed observations do not advance the checkpoint.
func (m *Monitor) Observe(o Observation) error {
	return m.ObserveDecision(ObservedDecision{Observation: o})
}

// ObserveDecision checks the business reply before advancing this monitor.
func (m *Monitor) ObserveDecision(d ObservedDecision) error {
	o := d.Observation
	if err := m.model.checkReply(m.saved.State, o.Event, d.Result); err != nil {
		return err
	}
	if !slices.Contains(m.events, o.Event) {
		return fmt.Errorf("%w: unknown event %q", ErrDiverged, o.Event)
	}
	next, actions, accepted := m.model.Step(m.saved.State, o.Event)
	if accepted != o.Handled {
		return fmt.Errorf("%w: handled %q", ErrDiverged, o.Event)
	}
	flags := slices.Clone(m.saved.Flags)
	edge := Transition{m.saved.State, o.Event, o.State, o.Actions}
	for i, c := range m.certificates {
		flag, ok := advanceStep(c.Rule, flags[i], edge, o.Handled, d.Result)
		if !ok {
			return fmt.Errorf("%w: rule %d %s for %s on %q", ErrProperty, i, c.Rule.Kind, c.Rule.subject(), o.Event)
		}
		flags[i] = flag
	}
	if next != o.State || !slices.Equal(actions, o.Actions) {
		return fmt.Errorf("%w on %q: expected %q with %q", ErrDiverged, o.Event, next, actions)
	}
	m.saved.State, m.saved.Flags = next, flags
	return nil
}

// Replay stops at the first failure and retains the valid prefix.
func (m *Monitor) Replay(stream []Observation) error {
	return replayStream(stream, m.Observe)
}

func (s monitorState) checksum() string {
	b, _ := json.Marshal(s) // only strings and booleans
	return digest(b)
}

// Checkpoint detects accidental corruption. Use trusted storage for authenticity.
func (m *Monitor) Checkpoint() ([]byte, error) {
	return json.Marshal(snapshot{1, m.saved, m.saved.checksum()})
}

// RestoreMonitor checks version, model binding, checksum and per-rule
// reachability before accepting a checkpoint from trusted storage.
func RestoreMonitor(declaration string, raw []byte) (*Monitor, error) {
	var snap snapshot
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&snap) != nil || dec.Decode(new(any)) != io.EOF || snap.Version != 1 || snap.Digest != snap.Data.checksum() {
		return nil, ErrCheckpoint
	}
	m, err := prepareMonitor(declaration)
	if err != nil {
		return nil, err
	}
	if m.saved.Model != snap.Data.Model || len(snap.Data.Flags) != len(m.certificates) {
		return nil, ErrCheckpoint
	}
	for i, c := range m.certificates {
		if !slices.Contains(c.Visits, Visit{snap.Data.State, snap.Data.Flags[i]}) {
			return nil, ErrCheckpoint
		}
	}
	m.saved = snap.Data
	return m, nil
}

// WriteMonitor generates a Go source file with a frozen declaration and
// constructors for live and resumed monitors. Use the same table for Generate.
func (t Table[S, E, A]) WriteMonitor(w io.Writer, pkg string) error {
	if !token.IsIdentifier(pkg) || pkg == "_" {
		return fmt.Errorf("invalid package name %q", pkg)
	}
	var b bytes.Buffer
	if err := t.Write(&b); err != nil {
		return err
	}
	if _, err := t.Check(); err != nil {
		return err
	}
	if len(t.Properties) == 0 && len(t.Progress) == 0 {
		return fmt.Errorf("expected a monitor rule")
	}
	source := fmt.Sprintf(monitorSource, pkg, b.String())
	if len(t.Properties) > 0 {
		source += safetyConstructors
	}
	if len(t.Progress) > 0 {
		source += progressConstructors
		if len(t.Properties) > 0 {
			source += pairConstructors
		}
	}
	src, err := format.Source([]byte(source))
	if err != nil {
		return err
	}
	_, err = w.Write(src)
	return err
}

const monitorSource = `// Code generated by lean-go-fsm. DO NOT EDIT.
package %s

import "github.com/franchb/lean-go-fsm/gotable"

const declaration=%q
`

const safetyConstructors = `
func NewMonitor(state string, actions []string)(*gotable.Monitor,error){
 return gotable.StartMonitor(declaration,state,actions)
}

func MigrateMonitor(previous string,data []byte)(*gotable.Monitor,error){
 return gotable.MigrateMonitor(previous,declaration,data)
}

func ResumeMonitor(data []byte)(*gotable.Monitor,error){
 return gotable.RestoreMonitor(declaration,data)
}
`
