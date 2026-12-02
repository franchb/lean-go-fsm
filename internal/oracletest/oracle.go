// Package oracletest compares public Go transitions with evaluations of the Lean source.
package oracletest

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

type Model[S, E, A fmt.Stringer] struct {
	States []S
	Events []E
	Step   func(S, E) (S, []A)
}

type transition struct {
	next    string
	actions []string
}
type key struct{ state, event string }

func (m Model[S, E, A]) load(t testing.TB) map[key]transition {
	t.Helper()
	data, err := os.ReadFile("testdata/oracle.tsv")
	if err != nil {
		t.Fatal(err)
	}
	table := make(map[key]transition)
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 3 {
			t.Fatalf("invalid Lean oracle row %q", line)
		}
		k := key{fields[0], fields[1]}
		if _, ok := table[k]; ok {
			t.Fatalf("duplicate oracle transition %v", k)
		}
		table[k] = transition{fields[2], fields[3:]}
	}
	if len(table) != len(m.States)*len(m.Events) {
		t.Fatal("state/event inventory does not match the oracle")
	}
	return table
}

func (m Model[S, E, A]) check(t *testing.T, table map[key]transition, s S, e E) S {
	t.Helper()
	k := key{s.String(), e.String()}
	want, ok := table[k]
	if !ok {
		t.Fatalf("missing Lean transition for %v", k)
	}
	next, actions := m.Step(s, e)
	names := make([]string, len(actions))
	for i, a := range actions {
		names[i] = a.String()
	}
	if next.String() != want.next || !slices.Equal(names, want.actions) {
		t.Fatalf("%v: got %s %v, Lean returned %s %v", k, next.String(), names, want.next, want.actions)
	}
	return next
}

func (m Model[S, E, A]) CheckTable(t *testing.T) {
	t.Helper()
	table := m.load(t)
	for _, s := range m.States {
		for _, e := range m.Events {
			m.check(t, table, s, e)
		}
	}
}

func (m Model[S, E, A]) Fuzz(f *testing.F) {
	f.Helper()
	table := m.load(f)
	for i := range m.States {
		f.Add(uint8(i), []byte{0, 1, 2, 3, 4, 2, 1})
	}
	f.Fuzz(func(t *testing.T, start uint8, events []byte) {
		s := m.States[int(start)%len(m.States)]
		for _, b := range events {
			s = m.check(t, table, s, m.Events[int(b)%len(m.Events)])
		}
	})
}
