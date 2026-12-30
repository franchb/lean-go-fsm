package gotable

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
)

// MigrateProgressMonitor preserves each pending budget from a trusted
// checkpoint. Rules must have the same triggers, ordered goals and bounds.
func MigrateProgressMonitor(previous, effective string, raw []byte) (*ProgressMonitor, error) {
	old, err := RestoreProgressMonitor(previous, raw)
	if err != nil {
		return nil, err
	}
	if _, err = migrationFlags(previous, effective, old.saved.State, nil); err != nil {
		return nil, err
	}
	next, err := newProgress(effective)
	if err != nil {
		return nil, err
	}
	next.saved.State = old.saved.State
	next.saved.Status = slices.Clone(old.saved.Status)
	if !next.valid(next.saved) {
		return nil, ErrCheckpoint
	}
	return next, nil
}

// MonitorPair follows one serialized stream for safety and progress.
// Position counts successful observations, including modeled refusals.
type MonitorPair struct {
	safety   *Monitor
	progress *ProgressMonitor
	position uint64
	workflow string // bound by Commits and preserved on restore and migration
}

func StartMonitorPair(doc, state string, actions []string) (*MonitorPair, error) {
	s, err := StartMonitor(doc, state, actions)
	if err != nil {
		return nil, err
	}
	p, err := StartProgressMonitor(doc, state, actions)
	if err != nil {
		return nil, err
	}
	return &MonitorPair{safety: s, progress: p}, nil
}

func (m *MonitorPair) Position() uint64     { return m.position }
func (m *MonitorPair) Status() []Obligation { return m.progress.Status() }

// Observe advances both monitors or neither.
func (m *MonitorPair) Observe(o Observation) error {
	return m.ObserveDecision(ObservedDecision{Observation: o})
}

// ObserveDecision checks the business reply before advancing this monitor.
func (m *MonitorPair) ObserveDecision(d ObservedDecision) error {

	if m.position == math.MaxUint64 {
		return fmt.Errorf("monitor position exhausted")
	}
	candidate := *m.safety
	if err := candidate.ObserveDecision(d); err != nil {
		return err
	}
	if err := m.progress.ObserveDecision(d); err != nil {
		return err
	}
	m.safety = &candidate
	m.position++
	return nil
}

type pairedSnapshot struct {
	Version  int             `json:"version"`
	Position uint64          `json:"position"`
	Workflow string          `json:"workflow,omitempty"`
	Safety   json.RawMessage `json:"safety"`
	Progress json.RawMessage `json:"progress"`
	Digest   string          `json:"digest"`
}

func (s pairedSnapshot) checksum() string {
	s.Digest = ""
	data, _ := json.Marshal(s)
	return digest(data)
}

// Checkpoint binds both summaries to one stream position. Keep it in
// trusted storage together with the application snapshot.
func (m *MonitorPair) Checkpoint() ([]byte, error) {
	safety, err := m.safety.Checkpoint()
	if err != nil {
		return nil, err
	}
	progress, err := m.progress.Checkpoint()
	if err != nil {
		return nil, err
	}
	s := pairedSnapshot{Version: 1, Position: m.position, Safety: safety, Progress: progress}
	if m.workflow != "" {
		s.Version, s.Workflow = 2, m.workflow
	}
	s.Digest = s.checksum()
	return json.Marshal(s)
}

// RestoreMonitorPair requires the expected position from the application log.
func RestoreMonitorPair(doc string, raw []byte, position uint64) (*MonitorPair, error) {
	return loadPair(doc, "", raw, position)
}

// MigrateMonitorPair moves both summaries across one compatible deployment.
func MigrateMonitorPair(previous, effective string, raw []byte, position uint64) (*MonitorPair, error) {
	if effective == "" {
		return nil, ErrCheckpoint
	}
	return loadPair(previous, effective, raw, position)
}

func loadPair(previous, effective string, raw []byte, position uint64) (*MonitorPair, error) {
	var snap pairedSnapshot
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&snap) != nil || d.Decode(new(any)) != io.EOF || snap.Digest != snap.checksum() || snap.Position != position {
		return nil, ErrCheckpoint
	}
	// Keep version 1 unbound pairs readable. A version 2 checkpoint must
	// retain its workflow even when resumed through RestoreMonitorPair.
	if !(snap.Version == 1 && snap.Workflow == "" || snap.Version == 2 && snap.Workflow != "") {
		return nil, ErrCheckpoint
	}
	var s *Monitor
	var p *ProgressMonitor
	var err error
	if effective == "" {
		s, err = RestoreMonitor(previous, snap.Safety)
		if err == nil {
			p, err = RestoreProgressMonitor(previous, snap.Progress)
		}
	} else {
		s, err = MigrateMonitor(previous, effective, snap.Safety)
		if err == nil {
			p, err = MigrateProgressMonitor(previous, effective, snap.Progress)
		}
	}
	if err != nil {
		return nil, err
	}
	if s.saved.State != p.saved.State {
		return nil, ErrCheckpoint
	}
	return &MonitorPair{safety: s, progress: p, position: position, workflow: snap.Workflow}, nil
}

const pairConstructors = `
func NewMonitorPair(state string,actions []string)(*gotable.MonitorPair,error){
 return gotable.StartMonitorPair(declaration,state,actions)
}
func ResumeMonitorPair(raw []byte,position uint64)(*gotable.MonitorPair,error){
 return gotable.RestoreMonitorPair(declaration,raw,position)
}
func MigrateMonitorPair(previous string,raw []byte,position uint64)(*gotable.MonitorPair,error){
 return gotable.MigrateMonitorPair(previous,declaration,raw,position)
}
`
