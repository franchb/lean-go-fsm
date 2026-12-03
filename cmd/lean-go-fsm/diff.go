package main

import (
	"bytes"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
)

var errSnapshotMigration = errors.New("state snapshot migration required")

func runDiff(args []string, out, diagnostics io.Writer) int {
	flags := flag.NewFlagSet("diff", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	flags.Usage = func() { fmt.Fprintln(diagnostics, "usage: lean-go-fsm diff [--check-snapshots] <old.json> <new.json>") }
	check := flags.Bool("check-snapshots", false, "exit 3 when old state snapshots need migration")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 2 {
		flags.Usage()
		return 2
	}
	if err := writeDiff(out, flags.Arg(0), flags.Arg(1), *check); err != nil {
		fmt.Fprintln(diagnostics, err)
		if errors.Is(err, errSnapshotMigration) {
			return 3
		}
		return 1
	}
	return 0
}

func writeDiff(out io.Writer, oldPath, newPath string, checkSnapshots bool) error {
	old, err := readTable(oldPath)
	if err != nil {
		return err
	}
	next, err := readTable(newPath)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprint(out, finiteDiff(old, next)); err != nil {
		return err
	}
	if checkSnapshots && !preservesSnapshotIDs(old, next) {
		return errSnapshotMigration
	}
	return nil
}

// The generated v1 state decoder checks the machine identity and one symbolic
// state ID. A caller may have persisted any state, including a history leaf.
func preservesSnapshotIDs(old, next modelTable) bool {
	if old.Machine != next.Machine {
		return false
	}
	states := nameSet(next.States)
	for _, id := range old.States {
		if !states[id] {
			return false
		}
	}
	return true
}

func finiteDiff(old, next modelTable) string {
	var b bytes.Buffer
	if old.Machine != next.Machine {
		fmt.Fprintf(&b, "machine %q -> %q\n", old.Machine, next.Machine)
	}
	if old.Initial != next.Initial {
		fmt.Fprintf(&b, "initial %q -> %q\n", old.Initial, next.Initial)
	}
	for _, group := range []struct {
		name          string
		before, after []string
	}{
		{"state", old.States, next.States},
		{"event", old.Events, next.Events},
		{"action", old.Actions, next.Actions},
	} {
		before := nameSet(group.before)
		after := nameSet(group.after)
		for _, id := range slices.Sorted(maps.Keys(before)) {
			if !after[id] {
				fmt.Fprintf(&b, "- %s %q\n", group.name, id)
			}
		}
		for _, id := range slices.Sorted(maps.Keys(after)) {
			if !before[id] {
				fmt.Fprintf(&b, "+ %s %q\n", group.name, id)
			}
		}
	}

	// EnabledEvents exposes declaration order. Compare the shared event kinds
	// so adding or removing a kind alone doesn't also produce an order change.
	oldOrder := sharedNames(old.Events, nameSet(next.Events))
	newOrder := sharedNames(next.Events, nameSet(old.Events))
	if !slices.Equal(oldOrder, newOrder) {
		fmt.Fprintf(&b, "event order %q -> %q\n", oldOrder, newOrder)
	}
	diffHandlers(&b, old.Transitions, next.Transitions)
	if b.Len() == 0 {
		return "No finite-control changes.\n"
	}
	return "Finite-control changes\n" + b.String()
}

func nameSet(ids []string) map[string]bool {
	names := make(map[string]bool, len(ids))
	for _, id := range ids {
		names[id] = true
	}
	return names
}

func sharedNames(ids []string, keep map[string]bool) []string {
	var shared []string
	for _, id := range ids {
		if keep[id] {
			shared = append(shared, id)
		}
	}
	return shared
}

type handlerKey struct{ source, event string }

func indexHandlers(rows []transition) map[handlerKey]transition {
	result := make(map[handlerKey]transition, len(rows))
	for _, row := range rows {
		result[handlerKey{row.Source, row.Event}] = row
	}
	return result
}

func diffHandlers(b *bytes.Buffer, old, next []transition) {
	before, after := indexHandlers(old), indexHandlers(next)
	keys := slices.Collect(maps.Keys(before))
	for k := range after {
		if _, exists := before[k]; !exists {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b handlerKey) int {
		return cmp.Or(cmp.Compare(a.source, b.source), cmp.Compare(a.event, b.event))
	})
	for _, k := range keys {
		prior, had := before[k]
		current, has := after[k]
		switch {
		case !had:
			fmt.Fprintf(b, "+ handler %q on %q => %q emits %q\n", k.source, k.event, current.Target, current.Actions)
		case !has:
			fmt.Fprintf(b, "- handler %q on %q => %q emits %q\n", k.source, k.event, prior.Target, prior.Actions)
		default:
			if prior.Target != current.Target {
				fmt.Fprintf(b, "target %q on %q: %q -> %q\n", k.source, k.event, prior.Target, current.Target)
			}
			if !slices.Equal(prior.Actions, current.Actions) {
				fmt.Fprintf(b, "actions %q on %q: %q -> %q\n", k.source, k.event, prior.Actions, current.Actions)
			}
		}
	}
}
