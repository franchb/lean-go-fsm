package consumer_test

import (
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/temporal"
)

func TestEventualResponse(t *testing.T) {
	type config struct {
		Phase     string
		OwesReply bool
	}
	type edge = temporal.Edge[config, string]
	start := config{"start", true}
	waiting := config{"waiting", true}
	retry := config{"retry", true}
	done := config{"waiting", false}
	pending := func(c config) bool { return c.OwesReply }
	for _, tc := range []struct {
		name        string
		wait, retry []edge
		problem     temporal.Problem
		exit        bool
	}{
		{"mutual wait", nil, nil, temporal.DeadEnd, false},
		{"closed", []edge{{Event: "timeout", To: retry}}, []edge{{Event: "retry", To: waiting}}, temporal.Cycle, false},
		{"optional exit", []edge{{Event: "timeout", To: retry}, {Event: "reply", To: done}}, []edge{{Event: "retry", To: waiting}}, temporal.Cycle, true},
		{"refusal counted", []edge{{Event: "refused", To: waiting}, {Event: "reply", To: done}}, nil, temporal.Cycle, true},
		{"refusal omitted", []edge{{Event: "reply", To: done}}, nil, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := func(c config) []edge {
				switch c {
				case start:
					return []edge{{Event: "ask", To: waiting}}
				case waiting:
					return tc.wait
				case retry:
					return tc.retry
				default:
					t.Fatal("expanded a discharged obligation")
					return nil
				}
			}
			r := temporal.Eventually(start, next, pending, 0)
			if tc.problem == "" {
				if r != nil {
					t.Fatal(r)
				}
				return
			}
			if r == nil || r.Problem != tc.problem || r.CanReachGoal != tc.exit || r.States[0] != start || len(r.Events)+1 != len(r.States) {
				t.Fatal(r)
			}
			for i, e := range r.Events {
				if !slices.Contains(next(r.States[i]), edge{Event: e, To: r.States[i+1]}) {
					t.Fatal("invalid witness", r)
				}
			}
			if tc.problem == temporal.Cycle && (r.CycleStart != 1 || r.States[len(r.Events)] != waiting) {
				t.Fatal(r)
			}
		})
	}
}

func TestLongObligationAndResourceLimit(t *testing.T) {
	const goal = 50000
	next := func(n int) []temporal.Edge[int, int] {
		return []temporal.Edge[int, int]{{Event: 1, To: n + 1}, {Event: 2, To: n + 2}}
	}
	pending := func(n int) bool { return n < goal }
	if r := temporal.Eventually(0, next, pending, 0); r != nil {
		t.Fatal(r.Problem)
	}
	if r := temporal.Eventually(0, next, pending, 7); r == nil || r.Problem != temporal.Incomplete || len(r.Events) != 7 {
		t.Fatal(r)
	}
}
