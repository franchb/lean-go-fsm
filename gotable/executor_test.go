package gotable

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
)

func executorExample() Table[label, label, label] {
	s := outcomeExample()
	s.Actions = []label{"save", "send", "unused"}
	s.Rows[0].Actions = []label{"save", "save", "send"}
	s.Rows[1].Actions = []label{"send"}
	s.Executor = &Executor[label]{Phases: []ActionPhase[label]{
		{"send", AfterCommit}, {"save", Transactional}, {"unused", Transactional},
	}}
	return s
}

func TestExecutorDeclaration(t *testing.T) {
	spec := executorExample()
	var b bytes.Buffer
	if err := spec.Write(&b); err != nil {
		t.Fatal(err)
	}
	got, err := Read(&b)
	if err != nil {
		t.Fatal(err)
	}
	if got.Executor == nil || !slices.Equal(got.Executor.Phases, []ActionPhase[string]{
		{"send", AfterCommit}, {"save", Transactional}, {"unused", Transactional},
	}) {
		t.Fatalf("lost phases: %+v", got.Executor)
	}
	m, err := got.Compile()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range got.Rows {
		next, actions, handled := m.Step(row.Source, row.Event)
		if !handled || next != row.Target || !slices.Equal(actions, row.Actions) {
			t.Fatal(row, next, actions, handled)
		}
	}
}

func TestExecutorValidation(t *testing.T) {
	type table = Table[label, label, label]
	for want, edit := range map[string]func(*table){
		"missing phase": func(s *table) { s.Executor.Phases = s.Executor.Phases[:2] },
		"duplicate phase": func(s *table) {
			s.Executor.Phases = append(s.Executor.Phases, ActionPhase[label]{"send", Transactional})
		},
		"unknown phase":  func(s *table) { s.Executor.Phases[1].Phase = "commit" },
		"unknown action": func(s *table) { s.Executor.Phases[1].Action = "typo" },
		"startup":        func(s *table) { s.Startup = []label{"save"} },
		"flat table":     func(s *table) { s.Hierarchy = &Layout{} },
		`"new" on "reserve": transactional action "save" at occurrence 3`: func(s *table) { s.Rows[0].Actions = []label{"save", "send", "save"} },
	} {
		t.Run(want, func(t *testing.T) {
			s := executorExample()
			edit(&s)
			var out bytes.Buffer
			if err := s.Write(&out); err == nil || !strings.Contains(err.Error(), want) || out.Len() != 0 {
				t.Fatalf("output=%q err=%v", out.String(), err)
			}
		})
	}
}

func TestExecutorUpgrade(t *testing.T) {
	old, next := executorExample(), executorExample()
	next.Executor = nil
	if _, err := Upgrade(next, old); err != nil {
		t.Fatal(err)
	}
	if _, err := Upgrade(old, next); !errors.Is(err, ErrIncompatible) {
		t.Fatal(err)
	}
	next = executorExample()
	slices.Reverse(next.Executor.Phases)
	if _, err := Upgrade(old, next); err != nil {
		t.Fatal(err)
	}
	next.Executor.Phases[0].Phase = AfterCommit
	if _, err := Upgrade(old, next); !errors.Is(err, ErrIncompatible) {
		t.Fatal(err)
	}
}
