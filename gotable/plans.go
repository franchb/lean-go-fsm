package gotable

import (
	"bytes"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

// EffectPlan has the public layout of a generated executor plan. Convert
// directly with gotable.EffectPlan(p) after decoding with the original codec.
type EffectPlan struct {
	Workflow, Operation string
	Actions             []string
	Next                int
}

// DecodedPlan includes one canonical payload per external occurrence.
// Include the action's arguments and any context that affects delivery,
// including recipients. Use a nil entry for an argument-free occurrence.
type DecodedPlan struct {
	Plan      EffectPlan
	Arguments [][]byte
}

// UpgradeWithPlans checks ordinary declaration compatibility and an ordered
// batch of durable records decoded by the two versions. Pass the complete
// batch under a consistent snapshot, including the acknowledged prefixes.
// Only the storage encoding may change. Argument meaning is compared using
// the caller's canonical bytes. This does not alter the live records.
func UpgradeWithPlans[S, E, A ~string](previous, candidate Table[S, E, A], before, after []DecodedPlan) (Table[S, E, A], error) {
	var zero Table[S, E, A]
	effective, err := Upgrade(previous, candidate)
	if err != nil {
		return zero, err
	}
	if len(before) != len(after) {
		return zero, fmt.Errorf("%w: changed plan count from %d to %d", ErrIncompatible, len(before), len(after))
	}
	if len(before) == 0 {
		return effective, nil
	}
	if previous.Executor == nil {
		return zero, fmt.Errorf("%w: missing previous executor", ErrIncompatible)
	}
	external := make(map[string]bool)
	for _, v := range previous.Executor.Phases {
		if v.Phase == AfterCommit {
			external[previous.Module()+".Action."+gofactory.Constructor(string(v.Action))] = true
		}
	}
	seen := make(map[[2]string]bool)
	for i, record := range before {
		key := [2]string{record.Plan.Workflow, record.Plan.Operation}
		if seen[key] {
			return zero, fmt.Errorf("%w: duplicate workflow and operation at plan %d", ErrIncompatible, i)
		}
		seen[key] = true
		if err := record.compare(after[i], external); err != nil {
			return zero, fmt.Errorf("%w: plan %d: %v", ErrIncompatible, i, err)
		}
	}
	return effective, nil
}

func (d DecodedPlan) compare(candidate DecodedPlan, external map[string]bool) error {
	p, q := d.Plan, candidate.Plan
	if p.Workflow == "" || p.Operation == "" || !utf8.ValidString(p.Workflow) || !utf8.ValidString(p.Operation) ||
		p.Workflow != q.Workflow || p.Operation != q.Operation {
		return fmt.Errorf("invalid or changed delivery identity")
	}
	if p.Next < 0 || p.Next > len(p.Actions) || p.Next != q.Next {
		return fmt.Errorf("invalid or changed cursor %d → %d", p.Next, q.Next)
	}
	if !slices.Equal(p.Actions, q.Actions) {
		return fmt.Errorf("changed external action order or count")
	}
	if len(p.Actions) != len(d.Arguments) || len(p.Actions) != len(candidate.Arguments) {
		return fmt.Errorf("expected one argument record per occurrence")
	}
	for i, action := range p.Actions {
		if !external[action] {
			return fmt.Errorf("unknown external action %q at ordinal %d", action, i)
		}
		if !bytes.Equal(d.Arguments[i], candidate.Arguments[i]) {
			return fmt.Errorf("changed arguments for %q at ordinal %d", action, i)
		}
	}
	return nil
}
