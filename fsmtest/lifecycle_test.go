package fsmtest

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const advanceRow = `{"source":"A","event":"advance","target":"B","enabled":true,"actions":["notify"]}`
const refusedRow = `{"source":"B","event":"advance","target":"B","enabled":false,"actions":[]}`
const lifecyclePairs = `{"schema":"lean-go-fsm/fixtures/v5","machine":"M","initial":"A","testedCommands":2,
"startup":["save","save","notify"],"restore":"everyBoundary","cases":[
[` + advanceRow + `,` + refusedRow + `],
[` + advanceRow + `,` + refusedRow + `,` + refusedRow + `]]}`

func TestParseLifecycle(t *testing.T) {
	if _, err := Parse([]byte(lifecyclePairs), "M", "A", "advance"); err == nil {
		t.Fatal("ordinary replay accepted a lifecycle suite")
	}
	if _, err := ParseOutcomes([]byte(lifecyclePairs), "M", "A", "advance"); err == nil {
		t.Fatal("outcome replay accepted a lifecycle suite")
	}
	for _, edit := range []struct{ original, replacement, reason string }{
		{"v5", "v4", "expected v5"},
		{`"restore":"everyBoundary",`, "", "expected v5"},
		{"everyBoundary", "none", "expected v5"},
		{`"startup":["save","save","notify"],`, "", "expected v5"},
		{`["save","save","notify"]`, "null", "expected v5"},
		{`"save"`, `""`, "expected v5"},
		{`"testedCommands":2`, `"testedCommands":0`, "expected v5"},
		{`"initial":"A"`, `"initial":"B"`, "expected complete cases"},
		{refusedRow + "," + refusedRow, refusedRow, "duplicate endpoint"},
		{`"enabled":false`, `"enabled":true`, "inconsistent step"},
		{`"actions":[]`, `"actions":["notify"]`, "invalid refusal"},
		{`"source":"A"`, `"source":"B"`, "invalid step"},
	} {
		input := strings.Replace(lifecyclePairs, edit.original, edit.replacement, 1)
		_, err := ParseLifecycle([]byte(input), "M", "A", "advance")
		if err == nil || !strings.Contains(err.Error(), edit.reason) {
			t.Errorf("%+v: got %v", edit, err)
		}
	}
}

func bindLifecycle(id, event, action string) ExecutionStep {
	return map[string]ExecutionStep{
		"save":   {Transactional, "Save", []string{id}},
		"notify": {AfterCommitCall, "Notify", []string{event}},
	}[action]
}

func testLifecycle(fault string, calls *[]string) LifecycleAdapter {
	state := ""
	return LifecycleAdapter{
		State: func() (string, error) { return state, nil },
		Open: func(id string) (bool, Execution, error) {
			*calls = append(*calls, id)
			if state != "" {
				got := Execution{Attempts: [][]ExecutionStep{{{Phase: RolledBack}}}}
				switch fault {
				case "restore commit":
					got.Attempts[0][0].Phase = Committed
				case "restore write":
					got.Committed = []string{"Save"}
				case "restore state":
					state = "A"
				case "restore call":
					got.Attempts[0] = append(got.Attempts[0], ExecutionStep{Phase: AfterCommitCall, Action: "Notify"})
				case "restore err":
					return false, got, errors.New("read failed")
				}
				return fault == "restore handled", got, nil
			}
			state = "A"
			local := ExecutionStep{Transactional, "Save", []string{"create"}}
			post := ExecutionStep{AfterCommitCall, "Notify", []string{""}}
			steps := []ExecutionStep{local, local, {Phase: Committed}, post}
			got := Execution{Attempts: [][]ExecutionStep{steps}, Committed: []string{"Save", "Save"}}
			switch fault {
			case "startup state":
				state = "B"
			case "startup write":
				got.Committed = got.Committed[:1]
			case "startup arg":
				steps[1].Args = nil
			case "startup commit":
				steps[2].Phase = Indeterminate
			case "early provider":
				steps[2], steps[3] = steps[3], steps[2]
			}
			return fault != "startup disabled", got, nil
		},
		Send: func(id, event string) (bool, Execution, error) {
			*calls = append(*calls, id+"/"+event)
			if state == "B" {
				return false, Execution{Attempts: [][]ExecutionStep{{{Phase: RolledBack}}}}, nil
			}
			state = "B"
			steps := []ExecutionStep{{Phase: Committed}, {AfterCommitCall, "Notify", []string{"advance"}}}
			if fault == "dispatch" {
				steps = steps[:1]
			}
			return true, Execution{Attempts: [][]ExecutionStep{steps}}, nil
		},
	}
}

func TestReplayLifecycle(t *testing.T) {
	spec, err := ParseLifecycle([]byte(lifecyclePairs), "M", "A", "advance")
	if err != nil || spec.TestedCommands() != 2 {
		t.Fatal(err)
	}
	for _, tc := range []struct{ fault, want string }{
		{"control", ""},
		{"startup state", `case 1 create: state "B", want "A"`},
		{"startup disabled", `command "create": accepted=false`},
		{"startup write", `command "create" attempt 1 phase durable occurrence 2`},
		{"startup arg", `command "create" attempt 1 phase transactional occurrence 2`},
		{"startup commit", `command "create" attempt 1 phase committed occurrence 1`},
		{"early provider", `command "create" attempt 1 phase afterCommit occurrence 1`},
		{"restore handled", `command "restore-0": accepted=true`},
		{"restore commit", `command "restore-0" attempt 1 phase rolledBack occurrence 1`},
		{"restore call", `command "restore-0" attempt 1 phase afterCommit occurrence 1`},
		{"restore write", `command "restore-0" attempt 1 phase durable occurrence 1`},
		{"restore state", `case 1 restore at boundary 1: state "A", want "B"`},
		{"restore err", `command "restore-0": read failed`},
		{"dispatch", `case 1 step 1 A/advance: command "1" attempt 1 phase afterCommit occurrence 1`},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			var calls []string
			err := ReplayLifecycle(spec, bindLifecycle, func() LifecycleAdapter {
				return testLifecycle(tc.fault, &calls)
			})
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("want %q, got %v", tc.want, err)
				}
				return
			}
			want := []string{
				"create", "restore-0", "1/advance", "restore-1", "2/advance", "restore-2",
				"create", "restore-0", "1/advance", "restore-1", "2/advance", "restore-2", "3/advance", "restore-3",
			}
			if err != nil || !slices.Equal(calls, want) {
				t.Fatalf("calls %v, err %v", calls, err)
			}
		})
	}
}

func TestLifecycleRequiresEvidence(t *testing.T) {
	spec, err := ParseLifecycle([]byte(lifecyclePairs), "M", "A", "advance")
	if err != nil {
		t.Fatal(err)
	}
	factory := func() LifecycleAdapter { return testLifecycle("", new([]string)) }
	if ReplayLifecycle(nil, bindLifecycle, factory) == nil ||
		ReplayLifecycle(spec, nil, factory) == nil ||
		ReplayLifecycle(spec, bindLifecycle, nil) == nil ||
		ReplayLifecycle(spec, bindLifecycle, func() LifecycleAdapter { return LifecycleAdapter{} }) == nil {
		t.Fatal("accepted missing evidence")
	}
	unknown := func(_, _, _ string) ExecutionStep { return ExecutionStep{} }
	if err := ReplayLifecycle(spec, unknown, factory); err == nil || !strings.Contains(err.Error(), `missing method or phase for "save"`) {
		t.Fatal(err)
	}
}

func TestLifecycleSilentStartup(t *testing.T) {
	data := []byte(`{"schema":"lean-go-fsm/fixtures/v5","machine":"M","initial":"A","testedCommands":1,
	"startup":[],"restore":"everyBoundary","cases":[
	[{"source":"A","event":"stay","target":"A","enabled":true,"actions":[]}]]}`)
	spec, err := ParseLifecycle(data, "M", "A", "stay")
	if err != nil || spec.TestedCommands() != 1 {
		t.Fatal(err)
	}
	factory := func() LifecycleAdapter {
		created := false
		commit := Execution{Attempts: [][]ExecutionStep{{{Phase: Committed}}}}
		return LifecycleAdapter{
			State: func() (string, error) { return "A", nil },
			Open: func(string) (bool, Execution, error) {
				if created {
					return false, Execution{Attempts: [][]ExecutionStep{{{Phase: RolledBack}}}}, nil
				}
				created = true
				return true, commit, nil
			},
			Send: func(string, string) (bool, Execution, error) { return true, commit, nil },
		}
	}
	if err := ReplayLifecycle(spec, bindLifecycle, factory); err != nil {
		t.Fatal(err)
	}
}
