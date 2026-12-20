package fsmtest

import (
	"errors"
	"strings"
	"testing"
)

const withOutcomes = `{"schema":"lean-go-fsm/fixtures/v4","machine":"M","testedCommands":1,"startup":["open"],"initial":"A","cases":[
 [{"source":"A","event":"reserve","target":"B","enabled":true,"result":"SoldOut","actions":[]}],
 [{"source":"A","event":"reserve","target":"B","enabled":true,"result":"SoldOut","actions":[]},
  {"source":"B","event":"reserve","target":"B","enabled":false,"result":"","actions":[]}]
]}`

func TestRequireCompleteOutcomes(t *testing.T) {
	if _, err := Parse([]byte(withOutcomes), "M", "A", "reserve"); err == nil {
		t.Fatal("ordinary runner cannot check replies")
	}
	if _, err := ParseOutcomes([]byte(sample), "M", "A", "pay", "wait"); err == nil {
		t.Fatal("accepted legacy suite")
	}
	for _, edit := range [][2]string{
		{`"startup":["open"],`, ""}, {`"testedCommands":1,`, ""}, {`"result":"SoldOut",`, ""},
		{`"SoldOut"`, `"Reserved"`}, {`"SoldOut"`, `""`}, {`"result":""`, `"result":"NoReply"`},
	} {
		input := strings.Replace(withOutcomes, edit[0], edit[1], 1)
		if _, err := ParseOutcomes([]byte(input), "M", "A", "reserve"); err == nil {
			t.Fatalf("accepted %v", edit)
		}
	}
}

func TestIndependentOutcomeChecks(t *testing.T) {
	s, err := ParseOutcomes([]byte(withOutcomes), "M", "A", "reserve")
	if err != nil {
		t.Fatal(err)
	}
	offline := errors.New("lost reply")
	for _, tc := range []struct {
		result    string
		transport error
		mismatch  string
	}{
		{"SoldOut", nil, ""}, {"Reserved", nil, `want "SoldOut"`}, {"SoldOut", offline, "lost reply"},
	} {
		err := ReplayOutcomes(s, func() OutcomeAdapter {
			state := "A"
			return OutcomeAdapter{
				Send: func(id, event string) (bool, string, error) {
					if state == "B" {
						return false, "", nil
					}
					state = "B"
					return true, tc.result, tc.transport
				},
				Observe: func() (Observation, error) { return Observation{state, []string{"open"}}, nil },
			}
		})
		if tc.mismatch == "" && err != nil || tc.mismatch != "" && (err == nil || !strings.Contains(err.Error(), tc.mismatch)) || tc.transport != nil && !errors.Is(err, tc.transport) {
			t.Fatalf("%v: %v", tc, err)
		}
	}
}
