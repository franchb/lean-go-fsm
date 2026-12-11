//go:build fixturecheck

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func renderFlatFixtures(t *testing.T, mode flatFixtureMode) string {
	t.Helper()
	var driver strings.Builder
	if err := flatFixtureDriver.Execute(&driver, mode); err != nil {
		t.Fatal(err)
	}
	return driver.String()
}

const orderModel = "../../examples/order/source/Order.lean"

func TestFlatFixtureOrderCoverage(t *testing.T) {
	driver := renderFlatFixtures(t, completeFixtures)
	// Count checked final witnesses, excluding the replayed setup steps.
	assertions := `
private def lastRows := fixtures.filterMap List.getLast?
example : lastRows.length = 30 ∧ (lastRows.filter Row.enabled).length = 10 ∧
    (lastRows.filter (fun r => !r.enabled)).length = 20 := by decide +kernel
example (s : State) (e : Event) : covered s e = true := by
  apply fixtures_cover s _ e rfl
  have all : ∀ t ∈ Fintype.elems, t ∈ machine.reachableStates.val :=  by decide +kernel
  exact (machine.reachableStates.property s).mp (all s (Fintype.complete s))
`
	var out bytes.Buffer
	if err := writeFixtures(&out, orderModel, driver+assertions); err != nil {
		t.Fatal(err)
	}

	checkMissingWitness(t, driver,
		"!rows.getLast?.any (fun row => row.source == .Created && row.event == .Ship)",
		"example : covered .Created .Ship = false := by decide +kernel")
}

func TestFlatFixtureTwoCommandCoverage(t *testing.T) {
	checkMissingWitness(t, renderFlatFixtures(t, twoCommandFixtures),
		"finalPair rows != some (.Created, .Ship, .Pay)",
		`example : unfiltered.length = 150 ∧ fixtures.length = 149 ∧
    (.Created, .Ship, .Pay) ∉ witnesses := by decide +kernel`)
}

// After filtering the cases, the remaining rows must still replay, and the
// control must confirm the missing witness. Restoring coverage must fail.
func checkMissingWitness(t *testing.T, driver, keep, control string) {
	t.Helper()
	incomplete := strings.Replace(driver, "private def fixtures :=", "private def unfiltered :=", 1)
	incomplete = strings.Replace(incomplete, "private def validFrom",
		"private def fixtures := unfiltered.filter fun rows => "+keep+"\n\nprivate def validFrom", 1)
	begin := strings.Index(incomplete, "private theorem fixtures_cover")
	end := strings.Index(incomplete, "private def rowJson")
	if begin < 0 || end <= begin {
		t.Fatal("missing coverage theorem in fixture driver")
	}
	var out bytes.Buffer
	if err := writeFixtures(&out, orderModel, incomplete[:begin]+control+"\n"+incomplete[end:]); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := writeFixtures(&out, orderModel, incomplete); err == nil || out.Len() != 0 {
		t.Fatalf("export with a missing witness returned %v and %d bytes", err, out.Len())
	}
}

func TestFlatFixtureSilentStay(t *testing.T) {
	root := t.TempDir()
	for _, sub := range []string{"source", "proof"} {
		if err := os.Mkdir(filepath.Join(root, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "source", "Silent.lean")
	for file, data := range map[string]string{
		path: `import LeanGoFsm.DSL
fsm Silent where
  states [Ready] events [Wait, Stop] actions [Notify] initial Ready
  transitions { Ready on Wait => Ready emits [] } default stay
`,
		filepath.Join(root, "proof-contract.json"): `{"module":"Silent","roots":["Silent.stepResult"],"source_dir":"source","proof_dir":"proof"}`,
	} {
		if err := os.WriteFile(file, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	driver := renderFlatFixtures(t, completeFixtures) + `
example : fixtures.map (List.map fun r => (r.event, r.enabled, r.target, r.actions)) =
    [[(.Wait, true, .Ready, [])], [(.Stop, false, .Ready, [])]] := by decide +kernel
`
	var out bytes.Buffer
	if err := writeFixtures(&out, path, driver); err != nil {
		t.Fatal(err)
	}
	var suite struct {
		Cases [][]struct {
			Enabled               *bool
			Event, Source, Target string
			Actions               []string
		}
	}
	if err := json.Unmarshal(out.Bytes(), &suite); err != nil {
		t.Fatal(err)
	}
	if len(suite.Cases) != 2 {
		t.Fatalf("got %d silent chart cases", len(suite.Cases))
	}
	for _, trace := range suite.Cases {
		if len(trace) != 1 {
			t.Fatalf("unexpected trace: %+v", trace)
		}
		row := trace[0]
		if row.Enabled == nil || *row.Enabled != (row.Event == "Silent.Event.Wait") ||
			row.Source != row.Target || len(row.Actions) != 0 {
			t.Fatalf("unexpected silent stay on the wire: %+v", row)
		}
	}
}
