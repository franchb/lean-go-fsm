package fsmtest

import (
	"errors"
	"strings"
	"testing"
)

const sample = `{"schema":"lean-go-fsm/fixtures/v2","machine":"M","initial":"A","cases":[
[{"source":"A","event":"pay","target":"B","enabled":true,"actions":["charge","log"]}],
[{"source":"A","event":"wait","target":"A","enabled":true,"actions":[]}],
[{"source":"A","event":"pay","target":"B","enabled":true,"actions":["charge","log"]},
 {"source":"B","event":"pay","target":"B","enabled":false,"actions":[]}],
[{"source":"A","event":"pay","target":"B","enabled":true,"actions":["charge","log"]},
 {"source":"B","event":"wait","target":"B","enabled":false,"actions":[]}]
]}`

func sampleSpec(t *testing.T) *Spec {
	t.Helper()
	events := []string{"pay", "wait"}
	s, err := Parse([]byte(sample), "M", "A", events...)
	// The caller may reuse its input buffer after Parse.
	events[0] = "overwritten"
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestParseRejectsIncompleteOrInconsistentEvidence(t *testing.T) {
	for name, edit := range map[string][2]string{
		"wrong machine":    {`"M"`, `"X"`},
		"wrong schema":     {"v2", "v1"},
		"wrong startup":    {`"initial":"A"`, `"initial":"B"`},
		"unconnected":      {`"source":"A"`, `"source":"B"`},
		"unknown event":    {`"pay"`, `"ship"`},
		"missing outcome":  {`"enabled":true,`, ""},
		"missing actions":  {`"actions":[]`, `"actions":null`},
		"refused setup":    {`"enabled":true,"actions":["charge","log"]},`, `"enabled":false,"actions":[]},`},
		"refused effect":   {`"enabled":false,"actions":[]`, `"enabled":false,"actions":["log"]`},
		"wrong prefix":     {`"charge","log"`, `"log","charge"`},
		"duplicate":        {`"event":"wait"`, `"event":"pay"`},
		"missing endpoint": {`[{"source":"A","event":"wait","target":"A","enabled":true,"actions":[]}],`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			data := strings.Replace(sample, edit[0], edit[1], 1)
			if _, err := Parse([]byte(data), "M", "A", "pay", "wait"); err == nil {
				t.Fatal("accepted bad fixture")
			}
		})
	}
	if _, err := Parse([]byte(sample), "M", "A", "pay", "wait", "never"); err == nil {
		t.Fatal("lost an entire event column")
	}
}

func TestWrongHandlers(t *testing.T) {
	s := sampleSpec(t)
	for _, tc := range []struct {
		name  string
		index int
		retry bool
		want  string
	}{
		{"wrong action order", 0, false, "want B with [charge log]"},
		{"silent loop refused", 1, false, "accepted=false"},
		{"false success", 2, false, "accepted=true"},
		{"duplicate effect", 0, true, "retry 1"},
		{"lost snapshot", 0, true, "after restart"},
		{"restart failed", 0, true, "offline"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Observation{State: "A"}
			h := Adapter{
				Observe: func() (Observation, error) { return got, nil },
				Restart: func() error {
					switch tc.name {
					case "lost snapshot":
						got = Observation{State: "A"}
					case "restart failed":
						return errors.New("offline")
					}
					return nil
				},
				Send: func(id, event string) (bool, error) {
					if event == "wait" {
						return false, nil
					}
					got.State = "B"
					got.Actions = append(got.Actions, "charge", "log")
					if tc.name == "wrong action order" {
						got.Actions = []string{"log", "charge"}
					}
					return true, nil
				},
			}
			err := s.replay(h, s.traces[tc.index], "", tc.retry)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %v, want %s", err, tc.want)
			}
		})
	}
}

func TestRaceRejectsDoubleCharge(t *testing.T) {
	s := sampleSpec(t)
	h := Adapter{
		Send:    func(string, string) (bool, error) { return true, nil },
		Observe: func() (Observation, error) { return Observation{"B", []string{"charge", "log", "charge", "log"}}, nil },
	}
	if err := s.race(h, Observation{State: "A"}, "pay", "pay"); err == nil || !strings.Contains(err.Error(), "no serial order") {
		t.Fatalf("double charge: %v", err)
	}
}

func TestConcurrentOrderRespectsCompletedCall(t *testing.T) {
	s := sampleSpec(t)
	before := Observation{State: "A"}
	after := Observation{"B", []string{"charge", "log"}}
	// Both accepted requires wait before pay. That order is legal only if
	// pay did not already finish when wait started.
	pay := call{"pay", true, nil, 1, 3}
	wait := call{"wait", true, nil, 2, 4}
	if !s.matches(before, after, wait, pay) || s.matches(before, after, pay, wait) {
		t.Fatal("wrong decision mapping")
	}
	wait.start = 4
	wait.end = 5
	if s.matches(before, after, wait, pay) {
		t.Fatal("reordered completed payment")
	}
}

func TestScenarioSelection(t *testing.T) {
	s := sampleSpec(t)
	for modes, want := range map[Option]int{handled: 2, refused: 2, retry: 4, concurrent: 8, handled | refused | retry | concurrent: 16} {
		seen := map[string]bool{}
		s.scenarios(modes, func(name string, trace []row, second string, restart bool) {
			if seen[name] || second == "overwritten" {
				t.Fatalf("unexpected case %s", name)
			}
			seen[name] = true
		})
		if len(seen) != want {
			t.Fatalf("mode %d produced %d cases, want %d", modes, len(seen), want)
		}
	}
}
