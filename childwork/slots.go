package childwork

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"

	model "github.com/franchb/lean-go-fsm/childwork/machine"
)

// Ticket identifies a single request in a reusable, named slot.
type Ticket[K ~string] struct {
	Instance   string `json:"instance"`
	Slot       K      `json:"slot"`
	Generation uint64 `json:"generation,string"`
}

// Slots is a bounded set of independent request owners. Serialize operations
// and commit the checkpoint with application state before sending a request.
type Slots[K ~string] struct {
	instance string
	sessions map[string]Session
}

var (
	ErrSlots         = errors.New("childwork: invalid request slots")
	ErrSlotBusy      = errors.New("childwork: slot already active")
	ErrSlotExhausted = errors.New("childwork: slot generation exhausted")
)

// NewSlots starts a new, uniquely identified workflow. Restore existing
// workflows with RestoreSlots to retain retired generations.
func NewSlots[K ~string](instance string, ids ...K) (*Slots[K], error) {
	if instance == "" || !utf8.ValidString(instance) || len(ids) == 0 {
		return nil, ErrSlots
	}
	p := &Slots[K]{instance: instance, sessions: make(map[string]Session, len(ids))}
	for _, id := range ids {
		key := string(id)
		if _, ok := p.sessions[key]; ok || key == "" || !utf8.ValidString(key) {
			return nil, ErrSlots
		}
		p.sessions[key] = New(instance)
	}
	return p, nil
}

// Request allocates the next generation. An exhausted slot never wraps.
func (p *Slots[K]) Request(id K) (Ticket[K], error) {
	s, ok := p.sessions[string(id)]
	if !ok {
		return Ticket[K]{}, ErrSlots
	}
	if s.State == model.StateRunning() {
		return Ticket[K]{}, ErrSlotBusy
	}
	next, effects := s.Begin()
	if len(effects) == 0 {
		return Ticket[K]{}, ErrSlotExhausted
	}
	p.sessions[string(id)] = next
	return Ticket[K]{p.instance, id, next.Attempt}, nil
}

// Pending reports the current ticket without allocating a generation.
func (p *Slots[K]) Pending(id K) (Ticket[K], bool) {
	s, ok := p.sessions[string(id)]
	if !ok || s.State != model.StateRunning() {
		return Ticket[K]{}, false
	}
	return Ticket[K]{p.instance, id, s.Attempt}, true
}

// Reply retires a matching request once. Deliver the result only on true.
func (p *Slots[K]) Reply(t Ticket[K]) bool { return p.retire(t, false) }

// Cancel retires a matching request. Delayed cancellations are harmless.
func (p *Slots[K]) Cancel(t Ticket[K]) bool { return p.retire(t, true) }

func (p *Slots[K]) retire(t Ticket[K], cancel bool) bool {
	active, ok := p.Pending(t.Slot)
	if !ok || active != t {
		return false
	}
	id := string(t.Slot)
	s := p.sessions[id]
	if cancel {
		s, _ = s.Cancel()
	} else {
		s, _ = s.Report(Result{Key: Key{Instance: t.Instance, Attempt: t.Generation}, Success: true})
	}
	p.sessions[id] = s
	return true
}

type slotSnapshot struct {
	Version  int                `json:"version"`
	Instance string             `json:"instance"`
	Sessions map[string]Session `json:"sessions"`
}

// Checkpoint includes idle slots so cancellation cannot reset the counter.
func (p *Slots[K]) Checkpoint() ([]byte, error) {
	if len(p.sessions) == 0 {
		return nil, ErrSlots
	}
	return json.Marshal(slotSnapshot{Version: 1, Instance: p.instance, Sessions: p.sessions})
}

// RestoreSlots requires trusted storage, the latest checkpoint, the same
// instance and exactly the same slot names. Their declaration order may change.
func RestoreSlots[K ~string](instance string, raw []byte, ids ...K) (*Slots[K], error) {
	p, err := NewSlots(instance, ids...)
	if err != nil {
		return nil, err
	}
	var saved slotSnapshot
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if !utf8.Valid(raw) || d.Decode(&saved) != nil || d.Decode(new(any)) != io.EOF || saved.Version != 1 ||
		saved.Instance != instance || len(p.sessions) != len(saved.Sessions) {
		return nil, ErrSlots
	}
	for id := range p.sessions {
		s, ok := saved.Sessions[id]
		if !ok || s.Instance != instance || s.Progress != (Progress{}) || s.State == model.StateFailed() {
			return nil, ErrSlots
		}
	}
	p.sessions = saved.Sessions
	return p, nil
}
