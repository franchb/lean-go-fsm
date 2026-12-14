package fsmtest

import (
	"fmt"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
)

// ConcurrentRetries races identical requests with the same ID at each typed
// fixture step. Both callers must see the original decision and a single trace.
func ConcurrentRetries() Option { return duplicates }

func restoreTyped[I, D, E any](schema string, row typedRow, count int, a TypedAdapter[I, D, E], log []E) error {
	if a.Restart == nil {
		return fmt.Errorf("missing Restart")
	}
	if err := a.Restart(); err != nil {
		return err
	}
	got, err := a.Observe()
	if err != nil {
		return err
	}
	if err := compareTyped(got, row.Target, row.Data, log); err != nil {
		return err
	}
	if err := sendTyped(schema, row, fmt.Sprint(count), a, log); err != nil {
		return err
	}
	return a.checkCount(count)
}

func runTyped[I, D, E any](f typedFile, rows []typedRow, modes Option, factory func() TypedAdapter[I, D, E]) error {
	if err := replayTyped(f, rows, factory(), modes&retry != 0); err != nil {
		return err
	}
	for j, row := range rows {
		if modes&duplicates != 0 {
			if err := raceTyped(f, rows[:j], [2]typedRow{row, row}, true, factory()); err != nil {
				return fmt.Errorf("duplicate step %d %s: %w", j, row.Class, err)
			}
		}
		if modes&concurrent != 0 && j+1 < len(rows) {
			if err := raceTyped(f, rows[:j], [2]typedRow{row, rows[j+1]}, false, factory()); err != nil {
				return fmt.Errorf("pair %d %s/%s: %w", j, row.Class, rows[j+1].Class, err)
			}
		}
	}
	return nil
}

type typedCall struct {
	id, reason string
	ok         bool
	err        error
	start, end uint32
}

func raceTyped[I, D, E any](f typedFile, prefix []typedRow, pair [2]typedRow, same bool, a TypedAdapter[I, D, E]) error {
	if err := replayTyped(f, prefix, a, false); err != nil {
		return err
	}
	if !same && a.Reference == nil {
		return fmt.Errorf("missing serial Reference")
	}
	var inputs [2]I
	var calls [2]typedCall
	for i, row := range pair {
		value, err := decodeValue[I](row.Input)
		if err != nil {
			return err
		}
		inputs[i] = value
		calls[i].id = fmt.Sprint(len(prefix) + 1 + i)
	}
	if same {
		calls[1].id = calls[0].id
	}
	var tick atomic.Uint32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range calls {
		wg.Go(func() {
			<-start
			c := &calls[i]
			c.start = tick.Add(1)
			c.ok, c.reason, c.err = a.Send(c.id, inputs[i])
			c.end = tick.Add(1)
		})
	}
	close(start)
	wg.Wait()
	for i, c := range calls {
		if c.err != nil {
			return fmt.Errorf("caller %d: %w", i, c.err)
		}
	}
	got, err := a.Observe()
	if err != nil {
		return err
	}
	if same {
		if err := a.checkCount(len(prefix) + 1); err != nil {
			return err
		}
		return checkDuplicate(f.Schema, prefix, pair[0], calls, got)
	}
	if err := a.checkCount(len(prefix) + 2); err != nil {
		return err
	}
	for _, first := range []int{0, 1} {
		if calls[1-first].end < calls[first].start {
			continue
		}
		match, err := serialTyped(f, prefix, pair, calls, first, a.Reference(), got)
		if err != nil {
			return fmt.Errorf("serial reference: %w", err)
		}
		if match {
			return nil
		}
	}
	return fmt.Errorf("no serial order for replies (%t,%q), (%t,%q) and observation %+v", calls[0].ok, calls[0].reason, calls[1].ok, calls[1].reason, got)
}

func checkDuplicate[D, E any](schema string, prefix []typedRow, row typedRow, calls [2]typedCall, got TypedObservation[D, E]) error {
	for i, c := range calls {
		if c.ok != *row.Enabled || schema == typedV2 && c.reason != row.Reason {
			return fmt.Errorf("caller %d got (%t,%q), want (%t,%q)", i, c.ok, c.reason, *row.Enabled, row.Reason)
		}
	}
	var log []E
	for _, r := range slices.Concat(prefix, []typedRow{row}) {
		var err error
		log, err = appendEffects(log, r)
		if err != nil {
			return err
		}
	}
	return compareTyped(got, row.Target, row.Data, log)
}

func serialTyped[I, D, E any](f typedFile, prefix []typedRow, pair [2]typedRow, calls [2]typedCall, first int, ref TypedAdapter[I, D, E], got TypedObservation[D, E]) (bool, error) {
	if err := replayTyped(f, prefix, ref, false); err != nil {
		return false, err
	}
	for _, i := range []int{first, 1 - first} {
		input, err := decodeValue[I](pair[i].Input)
		if err != nil {
			return false, err
		}
		ok, reason, err := ref.Send(calls[i].id, input)
		if err != nil {
			return false, err
		}
		if ok != calls[i].ok || f.Schema == typedV2 && reason != calls[i].reason {
			return false, nil
		}
	}
	want, err := ref.Observe()
	if err != nil {
		return false, err
	}
	return want.State == got.State && reflect.DeepEqual(want.Data, got.Data) &&
		(len(want.Effects) == 0 && len(got.Effects) == 0 || reflect.DeepEqual(want.Effects, got.Effects)), nil
}

func (a TypedAdapter[I, D, E]) checkCount(want int) error {
	if a.CommitCount == nil {
		return nil
	}
	got, err := a.CommitCount()
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("commit count %d, want %d", got, want)
	}
	return nil
}
