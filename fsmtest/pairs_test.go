package fsmtest

import (
	"strings"
	"testing"
)

const accept = `{"source":"A","event":"ok","target":"A","enabled":true,"actions":[]}`
const reject = `{"source":"A","event":"no","target":"A","enabled":false,"actions":[]}`

func pairCases(extra string) string {
	return `{"schema":"lean-go-fsm/fixtures/v3","machine":"M","initial":"A","cases":[` +
		`[` + accept + `,` + accept + `],[` + accept + `,` + reject + `],[` + reject + `,` + reject + `]` + extra + `]}`
}

func TestCompletePairs(t *testing.T) {
	tail := `,[` + reject + `,` + accept + `]`
	parse := func(ending string) (*Spec, error) { return Parse([]byte(pairCases(ending)), "M", "A", "ok", "no") }
	spec, err := parse(tail)
	if err != nil {
		t.Fatal(err)
	}
	for name, ending := range map[string]string{
		"missing": "", "duplicate": tail + tail, "short": `,[` + accept + `]`,
		"setup refusal":   `,[` + reject + `,` + reject + `,` + accept + `]`,
		"inconsistent":    strings.Replace(tail, `"enabled":true`, `"enabled":false`, 1),
		"invalid refusal": strings.Replace(tail, `"actions":[]`, `"actions":["emit"]`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parse(ending); err == nil {
				t.Fatal("accepted bad pair")
			}
		})
	}
	if err := Replay(spec, func() Adapter {
		stuck := false
		return Adapter{
			Observe: func() (Observation, error) { return Observation{State: "A"}, nil },
			Send: func(id, event string) (bool, error) {
				if event == "no" {
					stuck = true
				}
				return !stuck, nil
			},
		}
	}); err == nil || !strings.Contains(err.Error(), "step 2 A/ok") {
		t.Fatal(err)
	}
}

func TestPairOutcomes(t *testing.T) {
	data := strings.NewReplacer("v3", "v4", `"machine"`, `"testedCommands":2,"startup":[],"machine"`,
		`"enabled":true`, `"enabled":true,"result":"Seen"`, `"enabled":false`, `"enabled":false,"result":""`).Replace(pairCases(`,[` + reject + `,` + accept + `]`))
	spec, err := ParseOutcomes([]byte(data), "M", "A", "ok", "no")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseOutcomes([]byte(strings.Replace(data, "Seen", "Missed", 1)), "M", "A", "ok", "no"); err == nil {
		t.Fatal("accepted inconsistent result")
	}
	for _, step := range []string{"1", "2"} {
		err := ReplayOutcomes(spec, func() OutcomeAdapter {
			return OutcomeAdapter{
				Observe: func() (Observation, error) { return Observation{State: "A"}, nil },
				Send: func(id, event string) (bool, string, error) {
					if event == "no" {
						return false, "", nil
					}
					if id == step {
						return true, "Missed", nil
					}
					return true, "Seen", nil
				},
			}
		})
		if err == nil || !strings.Contains(err.Error(), "step "+step+" A/ok") {
			t.Fatal(err)
		}
	}
}
