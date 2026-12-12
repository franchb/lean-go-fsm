package migration

import (
	"fmt"
	"slices"

	"github.com/franchb/lean-go-fsm/internal/modeltable"
)

// View is the portable projection immediately after restoration or one
// journal entry. Encode application-specific records with stable identities
// and payloads. Preserve queue order, including ties between timer deadlines.
type View struct {
	State                      string
	Version                    uint64
	Data                       string
	Pending, Receipts, Intents []string
	Timers, Fired              []Timer
}

type Timer struct {
	Owner, Name                 string
	Activation, Generation, Due uint64
}

// Replay restores the checkpoint and returns a view at cut zero and after
// every operation. The adapter owns decoding and any schema migration.
type Replay func(checkpoint []byte, journal []string) ([]View, error)

type Status string

const (
	Match       Status = "match"
	Changed     Status = "changed"
	Unsupported Status = "unsupported"
)

// Finding identifies the first mismatch. Cut zero denotes restoration.
type Finding struct {
	Status   Status
	Compared int
	Cut      int
	Detail   string
}

// Report keeps finite control coverage separate from one sampled history.
type Report struct{ Finite, History Finding }

func unsupported(err error) Finding { return Finding{Status: Unsupported, Detail: err.Error()} }

// Review compares every old state/event pair under explicit renames and
// replays a supplied history in both versions on separate input copies.
// Candidate-only states and commands are outside the old contract.
func Review(before, after, renames, checkpoint []byte, journal []string, oldReplay, newReplay Replay) Report {
	old, err := modeltable.Decode(before)
	if err != nil {
		return Report{unsupported(err), unsupported(err)}
	}
	next, err := modeltable.Decode(after)
	if err != nil {
		return Report{unsupported(err), unsupported(err)}
	}
	names, err := modeltable.Renames(old, next, renames)
	if err != nil {
		return Report{unsupported(err), unsupported(err)}
	}
	rename := func(id string) string {
		if mapped, ok := names[id]; ok {
			return mapped
		}
		return id
	}
	return Report{finite(old, next, rename), history(old, next, rename, checkpoint, journal, oldReplay, newReplay)}
}

func index(t modeltable.Table) map[[2]string]modeltable.Transition {
	entries := make(map[[2]string]modeltable.Transition)
	for _, r := range t.Transitions {
		entries[[2]string{r.Source, r.Event}] = r
	}
	return entries
}

func finite(old, next modeltable.Table, rename func(string) string) Finding {
	out := Finding{Status: Match}
	if rename(old.Initial) != next.Initial {
		out.Status = Changed
		out.Detail = "initial state"
	}
	left, right := index(old), index(next)
	declared := modeltable.Names(next.Events)
	for _, state := range old.States {
		for _, event := range old.Events {
			a, handled := left[[2]string{state, event}]
			b, enabled := right[[2]string{rename(state), event}]
			out.Compared++
			if !declared[event] || handled != enabled || (handled && (rename(a.Target) != b.Target || !slices.Equal(a.Actions, b.Actions))) {
				if out.Status == Match {
					out.Status = Changed
					out.Detail = state + "/" + event
				}
			}
		}
	}
	return out
}

func observe(t modeltable.Table, b []byte, ops []string, run Replay) ([]View, error) {
	if run == nil {
		return nil, fmt.Errorf("no replay adapter")
	}
	views, err := run(slices.Clone(b), slices.Clone(ops))
	if err != nil {
		return nil, err
	}
	if len(views) != len(ops)+1 {
		return nil, fmt.Errorf("got %d views, want %d", len(views), len(ops)+1)
	}
	states := modeltable.Names(t.States)
	for i, v := range views {
		if !states[v.State] {
			return nil, fmt.Errorf("unknown state %q at cut %d", v.State, i)
		}
	}
	return views, nil
}

func difference(a, b View) string {
	switch {
	case a.State != b.State:
		return "state"
	case a.Version != b.Version:
		return "version"
	case a.Data != b.Data:
		return "data"
	case !slices.Equal(a.Pending, b.Pending):
		return "pending"
	case !slices.Equal(a.Receipts, b.Receipts):
		return "receipts"
	case !slices.Equal(a.Intents, b.Intents):
		return "intents"
	case !slices.Equal(a.Timers, b.Timers):
		return "timers"
	case !slices.Equal(a.Fired, b.Fired):
		return "fired"
	}
	return ""
}
func history(old, next modeltable.Table, rename func(string) string, checkpoint []byte, journal []string, a, b Replay) Finding {
	left, err := observe(old, checkpoint, journal, a)
	if err != nil {
		return unsupported(fmt.Errorf("baseline: %w", err))
	}
	right, err := observe(next, checkpoint, journal, b)
	if err != nil {
		return unsupported(fmt.Errorf("candidate: %w", err))
	}
	for i, v := range left {
		v.State = rename(v.State)
		if field := difference(v, right[i]); field != "" {
			return Finding{Changed, i + 1, i, field}
		}
	}
	return Finding{Status: Match, Compared: len(left)}
}
