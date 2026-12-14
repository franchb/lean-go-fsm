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

const diffUsage = "lean-go-fsm diff --typed <old.json> <new.json>\n       lean-go-fsm diff [--check-snapshots] [--renames file.json] [--witness [--from old-state-id]] <old.json> <new.json>"

type diffOptions struct {
	typed          bool
	checkSnapshots bool
	renameFile     string
	witness        bool
	from           string
}

func runDiff(args []string, out, diagnostics io.Writer) int {
	flags := flag.NewFlagSet("diff", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	flags.Usage = func() {
		fmt.Fprintln(diagnostics, "usage:", diffUsage)
	}
	var opts diffOptions
	flags.BoolVar(&opts.typed, "typed", false, "compare complete finite typed tables")
	flags.StringVar(&opts.renameFile, "renames", "", "JSON file of state rename pairs")
	flags.BoolVar(&opts.checkSnapshots, "check-snapshots", false, "exit 3 when old state snapshots need migration")
	flags.BoolVar(&opts.witness, "witness", false, "report a shortest distinguishing event sequence as JSON")
	flags.Func("from", "old state ID at which to start the witness search", func(id string) error {
		if id == "" {
			return errors.New("expected an old state ID")
		}
		opts.from = id
		return nil
	})
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 2 || (opts.from != "" && !opts.witness) || opts.typed && (opts.checkSnapshots || opts.renameFile != "" || opts.from != "") {
		flags.Usage()
		return 2
	}
	if err := writeDiff(out, flags.Arg(0), flags.Arg(1), opts); err != nil {
		fmt.Fprintln(diagnostics, err)
		if errors.Is(err, errSnapshotMigration) {
			return 3
		}
		return 1
	}
	return 0
}

func writeDiff(out io.Writer, oldPath, newPath string, opts diffOptions) error {
	if opts.typed {
		return writeTypedDiff(out, oldPath, newPath)
	}
	old, err := readTable(oldPath)
	if err != nil {
		return err
	}
	next, err := readTable(newPath)
	if err != nil {
		return err
	}
	var renames map[string]string
	if opts.renameFile != "" {
		data, err := os.ReadFile(opts.renameFile)
		if err != nil {
			return err
		}
		renames, err = modeltable.Renames(old, next, data)
		if err != nil {
			return fmt.Errorf("%s: %w", opts.renameFile, err)
		}
	}
	if opts.witness {
		err = writeWitness(out, old, next, renames, opts.from)
	} else {
		err = writeStructuralDiff(out, old, next, renames)
	}
	if err != nil {
		return err
	}
	if opts.checkSnapshots && !preservesSnapshotIDs(old, next, renames) {
		return errSnapshotMigration
	}
	return nil
}

func writeStructuralDiff(out io.Writer, old, next modelTable, renames map[string]string) error {
	var report bytes.Buffer
	for _, id := range slices.Sorted(maps.Keys(renames)) {
		fmt.Fprintf(&report, "rename state %q -> %q\n", id, renames[id])
	}
	if len(renames) > 0 {
		old = alignStates(old, renames)
	}
	report.WriteString(finiteDiff(old, next))
	_, err := report.WriteTo(out)
	return err
}

func renamedState(id string, renames map[string]string) string {
	if dest, ok := renames[id]; ok {
		return dest
	}
	return id
}

// Compare handler keys, destinations and the initial state using the reviewed IDs.
func alignStates(t modelTable, renames map[string]string) modelTable {
	t.Initial = renamedState(t.Initial, renames)
	t.States = slices.Clone(t.States)
	for i, id := range t.States {
		t.States[i] = renamedState(id, renames)
	}
	t.Transitions = slices.Clone(t.Transitions)
	for i, row := range t.Transitions {
		t.Transitions[i].Source = renamedState(row.Source, renames)
		t.Transitions[i].Target = renamedState(row.Target, renames)
	}
	return t
}

// The generated v1 state decoder checks the machine identity and one symbolic
// state ID. A caller may have persisted any state, including a history leaf.
func preservesSnapshotIDs(old, next modelTable, renames map[string]string) bool {
	if old.Machine != next.Machine {
		return false
	}
	states := modeltable.Names(next.States)
	for _, id := range old.States {
		if !states[renamedState(id, renames)] {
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
	shared := []string{}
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
