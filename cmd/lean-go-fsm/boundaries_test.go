package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/fsmtest"
	"github.com/franchb/lean-go-fsm/internal/stateless"
)

func TestTypedFixturesUseTriggerLocalThresholdsAndInheritedRoutes(t *testing.T) {
	const factory = `package p
import ("context"; "reflect"; "github.com/qmuntal/stateless")
func Review() *stateless.StateMachine {
	sm := stateless.NewStateMachine("waiting")
	sm.SetTriggerParameters("score", reflect.TypeOf(byte(0)))
	sm.SetTriggerParameters("vote", reflect.TypeOf(false))
	sm.Configure("parent").Permit("vote", "done")
	sm.Configure("waiting").SubstateOf("parent").
		Ignore("vote", func(_ context.Context, args ...any) bool { return !args[0].(bool) }).
		PermitDynamic("score", func(_ context.Context, args ...any) (stateless.State,error) {
			if args[0].(byte) == 42 { return "done", nil }
			return "later", nil
		})
	sm.Configure("done").Permit("reset", "waiting")
	sm.Configure("later").Permit("reset", "waiting")
	sm.Configure("unreachable").Ignore("score")
	return sm
}`
	path := filepath.Join(t.TempDir(), "review.go")
	if err := os.WriteFile(path, []byte(factory), 0644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := guardFixtures(&out, path, "Review"); err != nil {
		t.Fatal(err)
	}
	var suite fsmtest.TypedGuardSuite
	if err := json.Unmarshal(out.Bytes(), &suite); err != nil {
		t.Fatal(err)
	}
	if len(suite.Classes) != 8 || len(suite.Cases) != 3*8 {
		t.Fatal("wrong class or trace count", len(suite.Classes), len(suite.Cases))
	}
	var scores []uint8
	var votes []bool
	for _, trace := range suite.Cases {
		last := trace[len(trace)-1]
		args := last.Args()
		if last.Source != "waiting" {
			if (last.Source != "later" && last.Source != "done") || len(trace) != 2 || last.Enabled != (last.Trigger == "reset") {
				t.Fatal("unexpected reachable state or route", trace)
			}
			continue
		}
		switch last.Trigger {
		case "score":
			x := args[0].(byte)
			if len(args) != 1 || !last.Enabled || (x == 42) != (last.Target == "done") {
				t.Fatal("selector", args, last)
			}
			scores = append(scores, x)
		case "vote":
			flag := args[0].(bool)
			if len(args) != 1 || !last.Enabled || (flag && last.Target != "done") || (!flag && last.Target != "waiting") {
				t.Fatal("child ignore or parent fallback", args, last)
			}
			votes = append(votes, flag)
		case "reset":
			if len(args) != 0 || last.Enabled || last.Target != "waiting" {
				t.Fatal("undeclared trigger", args, last)
			}
		default:
			t.Fatal(last)
		}
	}
	if !slices.Equal(scores, []uint8{0, 41, 42, 43, 255}) || !slices.Equal(votes, []bool{false, true}) {
		t.Fatal(scores, votes)
	}
}

func TestTypedFixturesRejectClassCrossingDispatchBoundary(t *testing.T) {
	h, err := stateless.Parse(filepath.Join("..", "..", "tests", "stateless", "signatures.go"), "Review")
	if err != nil {
		t.Fatal(err)
	}
	// The class [0,127) would now cover two different routes for true.
	for _, d := range h.Dispatch {
		if d.Leaf == "waiting" && d.Event == "score" {
			d.WhenTrue[0].Limit = 126
		}
	}
	if _, _, err := typedGuardFixtures(h); err == nil || !strings.Contains(err.Error(), "no single route") {
		t.Fatal(err)
	}
}
