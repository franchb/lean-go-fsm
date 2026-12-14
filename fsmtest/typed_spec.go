package fsmtest

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

const (
	typedV1 = "lean-go-fsm/typed-fixtures/v1"
	typedV2 = "lean-go-fsm/typed-fixtures/v2"
)

type typedRow struct {
	Class, Source, Target, Reason string
	Input, Data                   json.RawMessage
	Enabled                       *bool
	Effects                       []json.RawMessage
}

type typedFile struct {
	Schema, Machine string
	Initial         struct {
		State string
		Data  json.RawMessage
	}
	Classes []struct {
		Name    string
		Enabled *bool
	}
	Reasons []string
	Cases   [][]typedRow
}

// TypedSpec is a validated v1 or v2 suite. Keep the checked export as the
// source of truth. Structural validation cannot authenticate fixture data.
type TypedSpec struct{ file typedFile }

// TypedCoverage counts the declarations and observations checked by ParseTyped.
type TypedCoverage struct{ Classes, Reasons, Cases, Steps int }

func (s *TypedSpec) Coverage() TypedCoverage {
	f := s.file
	counts := TypedCoverage{Classes: len(f.Classes), Reasons: len(f.Reasons), Cases: len(f.Cases)}
	for _, trace := range f.Cases {
		counts.Steps += len(trace)
	}
	return counts
}

// LoadTyped reads an export for a test. Supply the expected machine name
// to reject an otherwise valid export for a different machine.
func LoadTyped(t testing.TB, path string, machine ...string) *TypedSpec {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseTyped(data, machine...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// ParseTyped checks source continuity, decisions and coverage of the
// declared classes and rejection reasons. Inputs stay raw until replay.
func ParseTyped(data []byte, machine ...string) (*TypedSpec, error) {
	var f typedFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("fsmtest: %w", err)
	}
	if (f.Schema != typedV1 && f.Schema != typedV2) || f.Machine == "" || len(machine) > 1 || len(machine) == 1 && machine[0] != f.Machine {
		return nil, fmt.Errorf("fsmtest: unexpected typed schema %q or machine %q", f.Schema, f.Machine)
	}
	if f.Initial.State == "" || len(f.Initial.Data) == 0 || len(f.Cases) == 0 || len(f.Classes) == 0 {
		return nil, fmt.Errorf("fsmtest: incomplete typed suite")
	}
	if err := f.validate(); err != nil {
		return nil, fmt.Errorf("fsmtest: %w", err)
	}
	return &TypedSpec{file: f}, nil
}

func (f typedFile) validate() error {
	classes := make(map[string]bool)
	missing := make(map[string]bool)
	for _, c := range f.Classes {
		if c.Name == "" || c.Enabled == nil || missing[c.Name] {
			return fmt.Errorf("invalid or duplicate class %q", c.Name)
		}
		classes[c.Name] = *c.Enabled
		missing[c.Name] = true
	}
	reasons := make(map[string]bool)
	for _, code := range f.Reasons {
		if code == "" || reasons[code] || f.Schema != typedV2 {
			return fmt.Errorf("invalid or duplicate reason %q", code)
		}
		reasons[code] = true
	}
	for i, trace := range f.Cases {
		if len(trace) == 0 {
			return fmt.Errorf("empty case %d", i)
		}
		state := f.Initial.State
		for j, row := range trace {
			if err := row.check(state, f.Schema, classes, reasons); err != nil {
				return fmt.Errorf("case %d step %d: %w", i, j, err)
			}
			delete(missing, row.Class)
			if !*row.Enabled && f.Schema == typedV2 {
				reasons[row.Reason] = false
			}
			state = row.Target
		}
	}
	for _, c := range f.Classes {
		if missing[c.Name] {
			return fmt.Errorf("uncovered class %q", c.Name)
		}
	}
	for _, code := range f.Reasons {
		if reasons[code] {
			return fmt.Errorf("uncovered reason %q", code)
		}
	}
	return nil
}

func (r typedRow) check(state, schema string, classes, reasons map[string]bool) error {
	if r.Source != state || r.Target == "" || len(r.Input) == 0 || len(r.Data) == 0 || r.Effects == nil {
		return fmt.Errorf("incomplete or discontinuous row at %s", state)
	}
	if want, ok := classes[r.Class]; !ok || r.Enabled == nil || want != *r.Enabled {
		return fmt.Errorf("invalid class decision for %q", r.Class)
	}
	_, rejected := reasons[r.Reason]
	if schema == typedV2 && (r.Reason == "" || rejected == *r.Enabled) || schema == typedV1 && r.Reason != "" {
		return fmt.Errorf("invalid reason %q", r.Reason)
	}
	return nil
}
