package main

import (
	"bytes"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"

	"github.com/franchb/lean-go-fsm/internal/modeltable"
)

var errSnapshotMigration = errors.New("state snapshot migration required")

func runDiff(args []string, out, diagnostics io.Writer) int {
	flags := flag.NewFlagSet("diff", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	flags.Usage = func() {
		fmt.Fprintln(diagnostics, "usage: lean-go-fsm diff [--check-snapshots] [--renames file.json] <old.json> <new.json>")
	}
	renameFile := flags.String("renames", "", "JSON file of state rename pairs")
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
	if err := writeDiff(out, flags.Arg(0), flags.Arg(1), *check, *renameFile); err != nil {
		fmt.Fprintln(diagnostics, err)
		if errors.Is(err, errSnapshotMigration) {
			return 3
		}
		return 1
	}
	return 0
}

func writeDiff(out io.Writer, oldPath, newPath string, checkSnapshots bool, renameFile string) error {
	old, err := readTable(oldPath)
	if err != nil {
		return err
	}
	next, err := readTable(newPath)
	if err != nil {
		return err
	}
	var renames map[string]string
	if renameFile != "" {
		data, err := os.ReadFile(renameFile)
		if err != nil {
			return err
		}
		renames, err = modeltable.Renames(old, next, data)
		if err != nil {
			return fmt.Errorf("%s: %w", renameFile, err)
		}
	}
	var report bytes.Buffer
	for _, id := range slices.Sorted(maps.Keys(renames)) {
		fmt.Fprintf(&report, "rename state %q -> %q\n", id, renames[id])
	}
	if len(renames) > 0 {
		old = alignStates(old, renames)
	}
	report.WriteString(finiteDiff(old, next))
	if _, err := report.WriteTo(out); err != nil {
		return err
	}
	if checkSnapshots && !preservesSnapshotIDs(old, next) {
		return errSnapshotMigration
	}
	return nil
}

// Compare handler keys, destinations and the initial state using the reviewed IDs.
func alignStates(t modelTable, renames map[string]string) modelTable {
	rename := func(id string) string {
		if dest, ok := renames[id]; ok {
			return dest
		}
		return id
	}
	t.Initial = rename(t.Initial)
	t.States = slices.Clone(t.States)
	for i, id := range t.States {
		t.States[i] = rename(id)
	}
	t.Transitions = slices.Clone(t.Transitions)
	for i, row := range t.Transitions {
		t.Transitions[i].Source = rename(row.Source)
		t.Transitions[i].Target = rename(row.Target)
	}
	return t
}

// The generated v1 state decoder checks the machine identity and one symbolic
// state ID. A caller may have persisted any state, including a history leaf.
func preservesSnapshotIDs(old, next modelTable) bool {
	if old.Machine != next.Machine {
		return false
	}
	states := modeltable.Names(next.States)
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
		before := modeltable.Names(group.before)
		after := modeltable.Names(group.after)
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
	oldOrder := sharedNames(old.Events, modeltable.Names(next.Events))
	newOrder := sharedNames(next.Events, modeltable.Names(old.Events))
	if !slices.Equal(oldOrder, newOrder) {
		fmt.Fprintf(&b, "event order %q -> %q\n", oldOrder, newOrder)
	}
	diffHandlers(&b, old.Transitions, next.Transitions)
	if b.Len() == 0 {
		return "No finite-control changes.\n"
	}
	return "Finite-control changes\n" + b.String()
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
