package fsmtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

// TypedAdapter connects a fresh handler to a fixture. Send receives
// a distinct ID per step. Return the symbolic reason for v2, including None
// on acceptance. Observe returns the full data and cumulative effect log.
type TypedAdapter[I, D, E any] struct {
	Send    func(id string, input I) (accepted bool, reason string, err error)
	Observe func() (TypedObservation[D, E], error)
	// Restart reopens this instance for RestartAndRetry.
	Restart func() error
	// Reference supplies a fresh independent serial model for a reversed
	// pair. Concurrent modes require Send to be safe for two goroutines.
	Reference func() TypedAdapter[I, D, E]
	// CommitCount optionally detects repeated durable commits even on a
	// silent refusal. Count every command, including refused commands.
	CommitCount func() (int, error)
}

type TypedObservation[D, E any] struct {
	State   string
	Data    D
	Effects []E
}

const (
	reasonsRequired Option = 1 << 4
	effectsRequired Option = 1 << 5
	duplicates      Option = 1 << 6
)

// CheckReasons requires an explained v2 suite. V2 reasons are always checked.
func CheckReasons() Option { return reasonsRequired }

// CheckEffects explicitly requests the default ordered effect comparison.
func CheckEffects() Option { return effectsRequired }

func typedModes(spec *TypedSpec, options []Option) (Option, error) {
	if spec == nil || len(spec.file.Cases) == 0 {
		return 0, fmt.Errorf("fsmtest: missing typed suite")
	}
	var modes Option
	for _, o := range options {
		if o == 0 || o & ^(handled|refused|reasonsRequired|effectsRequired|retry|concurrent|duplicates) != 0 {
			return 0, fmt.Errorf("fsmtest: invalid typed option %d", o)
		}
		modes |= o
	}
	if modes&reasonsRequired != 0 && spec.file.Schema != typedV2 {
		return 0, fmt.Errorf("fsmtest: CheckReasons requires typed fixtures v2")
	}
	if modes&(handled|refused) == 0 {
		modes |= handled | refused
	}
	return modes, nil
}

// CheckTyped runs each selected case from a new handler. All rows through
// the last selected step are checked, including setup commands and refusals.
func CheckTyped[I, D, E any](t *testing.T, spec *TypedSpec, newHandler func(*testing.T) TypedAdapter[I, D, E], options ...Option) {
	t.Helper()
	modes, err := typedModes(spec, options)
	if err != nil {
		t.Fatal(err)
	}
	if newHandler == nil {
		t.Fatal("fsmtest: missing typed adapter factory")
	}
	for n, trace := range spec.file.Cases {
		rows := selected(trace, modes)
		if len(rows) == 0 {
			continue
		}
		t.Run(fmt.Sprintf("%s/case-%d", spec.file.Machine, n), func(t *testing.T) {
			if err := runTyped(spec.file, rows, modes, func() TypedAdapter[I, D, E] { return newHandler(t) }); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// ReplayTyped returns the first mismatch without failing the caller's test.
func ReplayTyped[I, D, E any](spec *TypedSpec, newHandler func() TypedAdapter[I, D, E], options ...Option) error {
	modes, err := typedModes(spec, options)
	if err != nil {
		return err
	}
	if newHandler == nil {
		return fmt.Errorf("fsmtest: missing typed adapter factory")
	}
	for n, trace := range spec.file.Cases {
		if rows := selected(trace, modes); len(rows) != 0 {
			if err := runTyped(spec.file, rows, modes, newHandler); err != nil {
				return fmt.Errorf("case %d: %w", n, err)
			}
		}
	}
	return nil
}

func selected(trace []typedRow, modes Option) []typedRow {
	for i := len(trace) - 1; i >= 0; i-- {
		if *trace[i].Enabled && modes&handled != 0 || !*trace[i].Enabled && modes&refused != 0 {
			return trace[:i+1]
		}
	}
	return nil
}

func decodeValue[T any](b json.RawMessage) (T, error) {
	var v T
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	d.DisallowUnknownFields()
	err := d.Decode(&v)
	return v, err
}

func compareTyped[D, E any](got TypedObservation[D, E], state string, data json.RawMessage, effects []E) error {
	want, err := decodeValue[D](data)
	if err != nil {
		return fmt.Errorf("data: %w", err)
	}
	if got.State != state || !reflect.DeepEqual(got.Data, want) {
		return fmt.Errorf("snapshot %s %+v, want %s %+v", got.State, got.Data, state, want)
	}
	if len(got.Effects) != len(effects) || len(effects) > 0 && !reflect.DeepEqual(got.Effects, effects) {
		return fmt.Errorf("effects %+v, want %+v", got.Effects, effects)
	}
	return nil
}

func replayTyped[I, D, E any](f typedFile, rows []typedRow, a TypedAdapter[I, D, E], restart bool) error {
	if a.Observe == nil || a.Send == nil {
		return fmt.Errorf("incomplete typed adapter")
	}
	var log []E
	got, err := a.Observe()
	if err != nil {
		return err
	}
	if err := compareTyped(got, f.Initial.State, f.Initial.Data, log); err != nil {
		return fmt.Errorf("initial: %w", err)
	}
	for j, row := range rows {
		log, err = appendEffects(log, row)
		if err != nil {
			return fmt.Errorf("step %d effect: %w", j, err)
		}
		id := fmt.Sprint(j + 1)
		if err := sendTyped(f.Schema, row, id, a, log); err != nil {
			return fmt.Errorf("step %d %s: %w", j, row.Class, err)
		}
		if restart {
			if err := restoreTyped(f.Schema, row, j+1, a, log); err != nil {
				return fmt.Errorf("restart step %d %s: %w", j, row.Class, err)
			}
		}
	}
	return nil
}

func sendTyped[I, D, E any](schema string, row typedRow, id string, a TypedAdapter[I, D, E], log []E) error {
	input, err := decodeValue[I](row.Input)
	if err != nil {
		return fmt.Errorf("input: %w", err)
	}
	ok, reason, err := a.Send(id, input)
	if err != nil {
		return err
	}
	if ok != *row.Enabled {
		return fmt.Errorf("accepted %v, want %v", ok, *row.Enabled)
	}
	if schema == typedV2 && reason != row.Reason {
		return fmt.Errorf("reason %s, want %s", reason, row.Reason)
	}
	got, err := a.Observe()
	if err != nil {
		return err
	}
	return compareTyped(got, row.Target, row.Data, log)
}

func appendEffects[E any](log []E, row typedRow) ([]E, error) {
	for _, raw := range row.Effects {
		effect, err := decodeValue[E](raw)
		if err != nil {
			return nil, err
		}
		log = append(log, effect)
	}
	return log, nil
}
