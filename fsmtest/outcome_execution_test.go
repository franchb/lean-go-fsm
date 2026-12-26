package fsmtest

import (
	"errors"
	"strings"
	"testing"
)

const soldOut = `{"source":"A","event":"reserve","target":"B","enabled":true,"result":"SoldOut","actions":["record","email"]}`
const disabledReserve = `{"source":"B","event":"reserve","target":"B","enabled":false,"result":"","actions":[]}`
const reservationPairs = `{"schema":"lean-go-fsm/fixtures/v4","machine":"M","testedCommands":2,"startup":[],"initial":"A","cases":[
 [` + soldOut + `,` + disabledReserve + `],
 [` + soldOut + `,` + disabledReserve + `,` + disabledReserve + `]
]}`

func bindReservation(id, event, action string) ExecutionStep {
	switch action {
	case "record":
		return ExecutionStep{Transactional, "Record", []string{id}}
	case "email":
		return ExecutionStep{AfterCommitCall, "Notify", []string{event}}
	}
	return ExecutionStep{}
}

func TestReplayOutcomeExecutions(t *testing.T) {
	spec, err := ParseOutcomes([]byte(reservationPairs), "M", "A", "reserve")
	if err != nil {
		t.Fatal(err)
	}
	lost := errors.New("lost transport reply")
	for _, tc := range []struct{ fault, want string }{
		{"", ""},
		{"wrong reply", `step 1 A/reserve: command "1": result="Reserved", want "SoldOut"`},
		{"wrong handler", `command "1" attempt 1 phase transactional occurrence 1`},
		{"lost write", "phase durable occurrence 1"},
		{"rolled back", "phase committed occurrence 1"},
		{"wrong state", `step 1 A/reserve: state "A", want "B"`},
		{"setup", `case 2 step 1 A/reserve: command "1": result=""`},
		{"disabled reply", `step 2 B/reserve: command "2": result="SoldOut", want ""`},
		{"accepted disabled", `step 2 B/reserve: command "2": accepted=true, want false`},
		{"commit disabled", `command "2" attempt 1 phase rolledBack occurrence 1`},
		{"transport", `step 2 B/reserve: command "2": lost transport reply`},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			cases, sends := 0, 0
			err := ReplayOutcomeExecutions(spec, bindReservation, func() OutcomeExecutionAdapter {
				cases++
				state := "A"
				return OutcomeExecutionAdapter{
					State: func() (string, error) { return state, nil },
					Send: func(id, event string) (bool, string, Execution, error) {
						sends++
						if state == "B" {
							got := Execution{Attempts: [][]ExecutionStep{{{Phase: RolledBack}}}}
							switch tc.fault {
							case "transport":
								return false, "", Execution{}, lost
							case "disabled reply":
								return false, "SoldOut", got, nil
							case "commit disabled":
								got.Attempts[0][0].Phase = Committed
							}
							return tc.fault == "accepted disabled", "", got, nil
						}
						state = "B"
						reply := "SoldOut"
						steps := []ExecutionStep{{Transactional, "Record", []string{id}}, {Phase: Committed}, {AfterCommitCall, "Notify", []string{event}}}
						got := Execution{Attempts: [][]ExecutionStep{steps}, Committed: []string{"Record"}}
						switch tc.fault {
						case "wrong reply":
							reply = "Reserved"
						case "wrong handler":
							steps[0], steps[2] = steps[2], steps[0]
						case "lost write":
							got.Committed = nil
						case "rolled back":
							steps[1].Phase = RolledBack
						case "wrong state":
							state = "A"
						case "setup":
							if cases == 2 {
								reply = ""
							}
						}
						return true, reply, got, nil
					},
				}
			})
			if tc.want == "" {
				if err != nil || cases != 2 || sends != 5 {
					t.Fatalf("cases=%d sends=%d: %v", cases, sends, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || tc.fault == "transport" && !errors.Is(err, lost) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestOutcomeExecutionRequiresEvidence(t *testing.T) {
	spec, err := ParseOutcomes([]byte(reservationPairs), "M", "A", "reserve")
	if err != nil {
		t.Fatal(err)
	}
	startup, err := ParseOutcomes([]byte(withOutcomes), "M", "A", "reserve")
	if err != nil {
		t.Fatal(err)
	}
	noSend := func() OutcomeExecutionAdapter {
		return OutcomeExecutionAdapter{State: func() (string, error) { return "A", nil }}
	}
	fresh := func() OutcomeExecutionAdapter {
		h := noSend()
		h.Send = func(string, string) (bool, string, Execution, error) {
			t.Fatal("dispatched with invalid evidence")
			return false, "", Execution{}, nil
		}
		return h
	}
	for i, err := range []error{
		ReplayOutcomeExecutions(nil, bindReservation, fresh),
		ReplayOutcomeExecutions(&OutcomeSpec{}, bindReservation, fresh),
		ReplayOutcomeExecutions(startup, bindReservation, fresh),
		ReplayOutcomeExecutions(spec, nil, fresh),
		ReplayOutcomeExecutions(spec, bindReservation, nil),
		ReplayOutcomeExecutions(spec, bindReservation, noSend),
		ReplayOutcomeExecutions(spec, func(_, _, _ string) ExecutionStep { return ExecutionStep{} }, fresh),
	} {
		if err == nil {
			t.Fatalf("case %d: accepted invalid evidence", i)
		}
	}
}
