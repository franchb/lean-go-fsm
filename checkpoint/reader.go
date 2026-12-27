// Package checkpoint tracks which ordered source occurrences have durable
// sink receipts. The caller owns the source, the sink and the cursor store.
package checkpoint

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/franchb/lean-go-fsm/checkpoint/internal/native"
)

// Occurrence identifies a record within a generation. Position orders the
// stream. ID must change if a retry replaces the record at that position.
type Occurrence struct {
	Position, ID uint64
}

// Ticket binds a sink response to one submission of one occurrence.
type Ticket struct {
	Generation, Position, ID, Attempt uint64
}

// Receipt describes the result of waiting on a sink submission.
type Receipt uint8

const (
	Confirmed Receipt = iota + 1 // Durable acceptance.
	TimedOut                     // The same attempt can still confirm.
	Failed                       // This attempt can never confirm.
)

// Policy selects how much of the current batch may be saved.
type Policy uint8

const (
	ReadyPrefix Policy = iota
	WholeBatch
)

// SaveResult reports what the caller learned from the cursor store.
// The zero value and unrecognized results require authoritative readback.
type SaveResult uint8

const (
	SaveUnknown SaveResult = iota
	SaveConfirmed
	SaveFailed
)

var (
	ErrNoAdvance  = errors.New("checkpoint: no confirmed advance")
	ErrSaveFailed = errors.New("checkpoint: save definitely failed")
	ErrUnknown    = errors.New("checkpoint: unresolved save, read back the cursor")
)

type slot struct {
	occ     Occurrence
	attempt uint64  // Zero until submitted.
	status  Receipt // Zero while awaiting a definitive receipt.
}

// Reader tracks one stream generation. Serialize all operations, including
// store callbacks. Do not copy a Reader or call back into it during Save.
type Reader struct {
	generation, saved, lastAttempt uint64
	slots                          []slot
	active                         int    // A shorter retry hides the matching tail without consuming it.
	unresolved                     uint64 // Either zero or a proposed position strictly above saved.
}

// New starts without receipt evidence. Use the authoritative cursor and a
// lastAttempt at least as high as any ticket previously issued in this
// generation, including before a restart.
func New(generation, saved, lastAttempt uint64) *Reader {
	return &Reader{generation: generation, saved: saved, lastAttempt: lastAttempt}
}

// Batch presents the next records after the saved cursor in source order.
// Numeric positions may be sparse. The caller must not omit intervening
// records. A changed occurrence invalidates all evidence from there onward.
func (r *Reader) Batch(records []Occurrence) error {
	if r.unresolved != 0 {
		return ErrUnknown
	}
	previous := r.saved
	for i, record := range records {
		if record.Position <= previous {
			return fmt.Errorf("checkpoint: record %d position %d must follow %d", i+1, record.Position, previous)
		}
		previous = record.Position
	}
	for i, record := range records {
		if i == len(r.slots) || record != r.slots[i].occ {
			r.slots = r.slots[:i]
			for _, next := range records[i:] {
				r.slots = append(r.slots, slot{occ: next})
			}
			break
		}
	}
	r.active = len(records)
	return nil
}

func find(slots []slot, position uint64) *slot {
	i, ok := slices.BinarySearchFunc(slots, position, func(s slot, pos uint64) int {
		return cmp.Compare(s.occ.Position, pos)
	})
	if !ok {
		return nil
	}
	return &slots[i]
}

func (r *Reader) ticket(s *slot) Ticket {
	return Ticket{r.generation, s.occ.Position, s.occ.ID, s.attempt}
}

// Submit returns a ticket for the active record. Send to the sink only when
// fresh is true. Record its attempt number durably before sending. Waiting
// again after a timeout reuses the ticket. A definite failure permits retry.
func (r *Reader) Submit(position uint64) (ticket Ticket, fresh bool, err error) {
	if r.unresolved != 0 {
		return Ticket{}, false, ErrUnknown
	}
	s := find(r.slots[:r.active], position)
	if s == nil {
		return Ticket{}, false, fmt.Errorf("checkpoint: position %d outside active batch", position)
	}
	if s.attempt != 0 && s.status != Failed {
		return r.ticket(s), false, nil
	}
	if r.lastAttempt == math.MaxUint64 {
		return Ticket{}, false, errors.New("checkpoint: attempt numbers exhausted")
	}
	r.lastAttempt++
	s.attempt, s.status = r.lastAttempt, 0
	return r.ticket(s), true, nil
}

// Receive returns whether the reply matched a pending ticket. A timeout
// leaves that ticket pending. Receipts may arrive for a retained tail.
// During an unresolved save, buffer replies and retry them after ReadBack.
func (r *Reader) Receive(t Ticket, reply Receipt) bool {
	if r.unresolved != 0 {
		return false
	}
	s := find(r.slots, t.Position)
	if s == nil || s.attempt == 0 || s.status != 0 || r.ticket(s) != t {
		return false
	}
	switch reply {
	case TimedOut:
	case Confirmed, Failed:
		s.status = reply
	default:
		return false
	}
	return true
}

// Saved returns the last confirmed source position. It returns (0, false)
// while a cursor write is unresolved, even if that write actually landed.
func (r *Reader) Saved() (uint64, bool) {
	if r.unresolved != 0 {
		return 0, false
	}
	return r.saved, true
}

// Proposal returns the furthest position allowed by policy and whether it
// advances the cursor. With no advance it returns Saved's position.
func (r *Reader) Proposal(policy Policy) (position uint64, advance bool) {
	if r.unresolved != 0 {
		return 0, false
	}
	if policy != ReadyPrefix && policy != WholeBatch {
		return r.saved, false
	}
	frontier := extracted.Frontier{Through: r.saved}
	for _, s := range r.slots[:r.active] {
		frontier = extracted.Scan(frontier, s.occ.Position, s.status == Confirmed)
		if frontier.Blocked {
			break
		}
	}
	position = extracted.Choose(r.saved, frontier, policy == WholeBatch)
	return position, position > r.saved
}

// Save invokes write once for an advancing proposal. Report SaveFailed only
// if storage definitely did not advance. A lost reply blocks further work
// until ReadBack resolves it. The callback must write exactly its argument.
func (r *Reader) Save(policy Policy, write func(uint64) SaveResult) error {
	if r.unresolved != 0 {
		return ErrUnknown
	}
	if write == nil || (policy != ReadyPrefix && policy != WholeBatch) {
		return errors.New("checkpoint: expected a policy and save callback")
	}
	position, ok := r.Proposal(policy)
	if !ok {
		return ErrNoAdvance
	}
	r.unresolved = position
	switch write(position) {
	case SaveConfirmed:
		r.consume(position)
	case SaveFailed:
		r.unresolved = 0
		return ErrSaveFailed
	default:
		return ErrUnknown
	}
	return nil
}

// ReadBack resolves a lost save reply using the settled authoritative
// position. A different generation or unexpected cursor leaves it unresolved.
func (r *Reader) ReadBack(generation, position uint64) error {
	if r.unresolved == 0 {
		return errors.New("checkpoint: no unresolved save")
	}
	if generation != r.generation || (position != r.saved && position != r.unresolved) {
		return fmt.Errorf("%w: unexpected generation %d or position %d", ErrUnknown, generation, position)
	}
	r.consume(position)
	return nil
}

func (r *Reader) consume(position uint64) {
	for r.active > 0 && r.slots[0].occ.Position <= position {
		r.slots = r.slots[1:]
		r.active--
	}
	r.saved, r.unresolved = position, 0
}
