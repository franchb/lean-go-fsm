package gotable

import (
	"fmt"
	"reflect"
	"slices"
)

// InferenceConflict witnesses two valid prefixes with the same old checkpoint
// but different flags for the extended policy.
type InferenceConflict struct {
	State                 string
	Before                []bool
	Left, Right           []string
	LeftFlags, RightFlags []bool
}

func (c *InferenceConflict) Error() string {
	left := fmt.Sprintf("%q gives %v", c.Left, c.LeftFlags)
	right := fmt.Sprintf("%q gives %v", c.Right, c.RightFlags)
	return fmt.Sprintf("%v at %q: %s, %s", ErrReplayRequired, c.State, left, right)
}
func (c *InferenceConflict) Unwrap() error { return ErrReplayRequired }

type InferenceRow struct {
	State         string
	Before, After []bool
	Prefix        []string
}

type Inference struct {
	Reachable []InferenceRow
	Unique    []InferenceRow
	Conflicts []InferenceConflict
}

func (i *Inference) resolve(s string, flags []bool) ([]bool, error) {
	for j := range i.Conflicts {
		c := &i.Conflicts[j]
		if c.State == s && slices.Equal(c.Before, flags) {
			return nil, c
		}
	}
	for _, r := range i.Unique {
		if r.State == s && slices.Equal(r.Before, flags) {
			return slices.Clone(r.After), nil
		}
	}
	return nil, ErrCheckpoint
}

func (i *Inference) group() {
	groups := map[string][]InferenceRow{}
	var keys []string
	for _, r := range i.Reachable {
		k := (Memory{State: r.State, Flags: r.Before}).key()
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], r)
	}
	for _, k := range keys {
		rows := groups[k]
		a := rows[0]
		if len(rows) == 1 {
			i.Unique = append(i.Unique, a)
			continue
		}
		b := rows[1]
		i.Conflicts = append(i.Conflicts, InferenceConflict{a.State, a.Before, a.Prefix, b.Prefix, a.After, b.After})
	}
}

// InferMemory explores old commands only. Supply a normalized effective
// upgrade with the original rules first and an explicit InferenceLimit.
func InferMemory(before, after Table[string, string, string]) (*Inference, error) {
	if after.InferenceLimit <= 0 || len(before.Properties) == 0 || len(after.Properties) <= len(before.Properties) {
		return nil, ErrReplayRequired
	}
	if !reflect.DeepEqual(after.Properties[:len(before.Properties)], before.Properties) || !reflect.DeepEqual(after.Progress, before.Progress) {
		return nil, ErrReplayRequired
	}
	if _, err := Upgrade(before, after); err != nil {
		return nil, err
	}
	certs, err := after.Check()
	if err != nil {
		return nil, err
	}
	machine, err := after.Compile()
	if err != nil {
		return nil, err
	}
	return exploreFlags(before, after, certs, machine)
}

func exploreFlags(before, after Table[string, string, string], certs []Certificate, machine *Machine[string, string, string]) (*Inference, error) {
	flags := make([]bool, len(certs))
	for i, c := range certs {
		flags[i], _ = advance(c.Rule, false, "", after.Startup)
	}
	first := Memory{State: after.Initial, Flags: flags}
	queue := []Memory{first}
	paths := map[string][]string{first.key(): {}}
	inference := &Inference{}
	for pos := 0; pos < len(queue); pos++ {
		m := queue[pos]
		prefix := paths[m.key()]
		inference.Reachable = append(inference.Reachable, InferenceRow{m.State, m.Flags[:len(before.Properties)], m.Flags, prefix})
		for _, e := range before.Events {
			d := machine.Decide(m.State, e)
			next := m.next(certs, nil, Observation{e, d.Handled, d.State, d.Actions}, d.Result)
			k := next.key()
			if _, ok := paths[k]; ok {
				continue
			}
			if len(queue) >= after.InferenceLimit {
				return nil, fmt.Errorf("%w: exceeded inference limit %d", ErrReplayRequired, after.InferenceLimit)
			}
			paths[k] = append(slices.Clone(prefix), e)
			queue = append(queue, next)
		}
	}
	inference.group()
	return inference, nil
}
