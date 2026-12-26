package fsmtest

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckExecution(t *testing.T) {
	local := ExecutionStep{Transactional, "hold", []string{"slot 1"}}
	commit, rollback := ExecutionStep{Phase: Committed}, ExecutionStep{Phase: RolledBack}
	notify := ExecutionStep{AfterCommitCall, "notify", []string{"client"}}
	first := []ExecutionStep{local, rollback}
	second := []ExecutionStep{local, local, commit, notify}
	durable := []string{"hold", "hold"}
	want := Execution{[][]ExecutionStep{first, second}, durable}
	for _, tc := range []struct {
		name     string
		got      Execution
		location string
	}{
		{"correct", want, ""},
		{"attempt one leaked", Execution{[][]ExecutionStep{{local, rollback, notify}, second}, durable}, "1 phase afterCommit occurrence 1"},
		{"missing retry", Execution{[][]ExecutionStep{first}, durable}, "2 phase transactional occurrence 1"},
		{"extra attempt", Execution{[][]ExecutionStep{first, second, {rollback}}, durable}, "3 phase begin occurrence 1"},
		{"lost repeated call", Execution{[][]ExecutionStep{first, {local, commit, notify}}, durable}, "2 phase transactional occurrence 2"},
		{"extra local call", Execution{[][]ExecutionStep{first, {local, local, local, commit, notify}}, durable}, "2 phase transactional occurrence 3"},
		{"before commit", Execution{[][]ExecutionStep{first, {local, local, notify, commit}}, durable}, "2 phase afterCommit occurrence 1"},
		{"lost delivery", Execution{[][]ExecutionStep{first, {local, local, commit}}, durable}, "2 phase afterCommit occurrence 1"},
		{"wrong durable effects", Execution{want.Attempts, []string{"hold"}}, "2 phase durable occurrence 2"},
		{"wrong arguments", Execution{[][]ExecutionStep{{{Transactional, "hold", []string{"slot", "1"}}, rollback}, second}, durable}, "1 phase transactional occurrence 1"},
		{"false commit", Execution{[][]ExecutionStep{{local, commit}, second}, durable}, "1 phase rolledBack occurrence 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckExecution("cancel", want, tc.got)
			if tc.location == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), `command "cancel" attempt `+tc.location) {
				t.Fatal(err)
			}
		})
	}
}

func TestCheckExecutionExpectations(t *testing.T) {
	unknown := ExecutionStep{Phase: Indeterminate}
	local := ExecutionStep{Phase: Transactional, Action: "log"}
	lost := Execution{Attempts: [][]ExecutionStep{{local, unknown}}, Committed: []string{"log"}}
	if err := CheckExecution("save", lost, lost); err != nil {
		t.Fatal(err)
	}
	for _, steps := range [][][]ExecutionStep{
		nil, {}, {{}}, {{local}}, {{{Phase: "guess"}}}, {{{Phase: Committed, Args: []string{"unexpected"}}}},
		{{unknown, {Phase: AfterCommitCall, Action: "notify"}}}, {{unknown}, {unknown}},
		{{{Phase: Committed}, local}}, {{{Phase: Committed}, {Phase: Committed}}},
	} {
		x := Execution{Attempts: steps}
		if err := CheckExecution("save", x, x); err == nil {
			t.Fatalf("accepted malformed expectation: %+v", x)
		}
	}
}

func paymentExecution(fault string, setup bool) ExecutionAdapter {
	state := "A"
	return ExecutionAdapter{
		State: func() (string, error) {
			if fault == "offline" {
				return "", errors.New("offline")
			}
			return state, nil
		},
		Send: func(id, event string) (bool, Execution, error) {
			if state == "B" {
				return fault == "wrong reply", Execution{Attempts: [][]ExecutionStep{{{Phase: RolledBack}}}}, nil
			}
			if event == "wait" {
				return true, Execution{Attempts: [][]ExecutionStep{{{Phase: Committed}}}}, nil
			}
			if fault == "send failed" {
				return false, Execution{}, errors.New("connection closed")
			}
			if fault != "wrong state" {
				state = "B"
			}
			if setup && fault == "setup argument" {
				id = "wrong"
			}
			steps := []ExecutionStep{{Transactional, "charge", []string{id}}, {Phase: Committed}, {AfterCommitCall, "audit", []string{"pay"}}}
			if fault == "missing commit" {
				steps = steps[:1]
			}
			return true, Execution{[][]ExecutionStep{steps}, []string{"charge"}}, nil
		},
	}
}

func TestReplayExecutions(t *testing.T) {
	bind := func(id, event, action string) ExecutionStep {
		switch action {
		case "charge":
			return ExecutionStep{Transactional, "charge", []string{id}}
		case "log":
			return ExecutionStep{AfterCommitCall, "audit", []string{event}}
		default:
			return ExecutionStep{}
		}
	}
	s := sampleSpec(t)
	for _, tc := range []struct{ fault, want string }{
		{"", ""}, {"missing commit", "phase committed occurrence 1"}, {"setup argument", "case 3 step 1 A/pay"},
		{"wrong reply", "accepted=true"}, {"wrong state", `state "A", want "B"`},
		{"offline", "observe state: offline"}, {"send failed", "connection closed"},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			cases := 0
			err := ReplayExecutions(s, bind, func() ExecutionAdapter {
				cases++
				return paymentExecution(tc.fault, cases == 3)
			})
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatal(err)
			}
		})
	}
}

func TestExecutionPairs(t *testing.T) {
	s, err := Parse([]byte(pairCases(`,[`+reject+`,`+accept+`]`)), "M", "A", "ok", "no")
	if err != nil {
		t.Fatal(err)
	}
	noop := func(_, _, _ string) ExecutionStep { t.Fatal("unexpected call"); return ExecutionStep{} }
	err = ReplayExecutions(s, noop, func() ExecutionAdapter {
		return ExecutionAdapter{
			State: func() (string, error) { return "A", nil },
			Send: func(id, event string) (bool, Execution, error) {
				outcome := RolledBack
				if event == "ok" && id == "1" {
					outcome = Committed
				}
				return event == "ok", Execution{Attempts: [][]ExecutionStep{{{Phase: outcome}}}}, nil
			},
		}
	})
	if err == nil || !strings.Contains(err.Error(), `step 2 A/ok: command "2" attempt 1 phase committed`) {
		t.Fatal(err)
	}
}

func TestExecutionBindings(t *testing.T) {
	s := sampleSpec(t)
	fresh := func() ExecutionAdapter {
		return ExecutionAdapter{
			State: func() (string, error) { return "A", nil },
			Send: func(string, string) (bool, Execution, error) {
				t.Fatal("invalid bindings dispatched")
				return false, Execution{}, nil
			},
		}
	}
	for _, phase := range []ExecutionPhase{"", Committed, AfterCommitCall} {
		err := ReplayExecutions(s, func(_, _, action string) ExecutionStep {
			if action == "charge" {
				return ExecutionStep{Phase: phase, Action: action}
			}
			return ExecutionStep{Phase: Transactional, Action: action}
		}, fresh)
		if err == nil {
			t.Fatal("accepted invalid binding", phase)
		}
	}
}

func TestExecutionMissingEvidence(t *testing.T) {
	s := sampleSpec(t)
	bind := func(_, _, _ string) ExecutionStep { return ExecutionStep{} }
	empty := func() ExecutionAdapter { return ExecutionAdapter{} }
	noState := func() ExecutionAdapter {
		return ExecutionAdapter{
			State: func() (string, error) { return "", nil },
			Send: func(string, string) (bool, Execution, error) {
				t.Fatal("missing state")
				return false, Execution{}, nil
			},
		}
	}
	for i, err := range []error{
		ReplayExecutions(nil, bind, empty),
		ReplayExecutions(s, nil, empty),
		ReplayExecutions(s, bind, nil),
		ReplayExecutions(s, bind, empty),
		ReplayExecutions(s, bind, noState),
	} {
		if err == nil {
			t.Fatalf("case %d: accepted missing callback or state", i)
		}
	}
}
