package main

import (
	"bytes"
	"strings"
	"testing"
)

func leanRevocation() modelTable {
	const (
		live    = "Access.State.Live"
		done    = "Access.State.done"
		revoke  = "Access.Event.revoke"
		retry   = "Access.Event.Retry"
		confirm = "Access.Event.Confirm"
		local   = "Access.Action.Invalidate"
		post    = "Access.Action.notify"
	)
	return modelTable{
		Schema: tableSchema, Machine: "Access", Initial: live,
		States: []string{live, done}, Events: []string{revoke, retry, confirm}, Actions: []string{local, post},
		Transitions: []transition{
			{Source: live, Event: revoke, Target: done, Actions: []string{local, local, post, post}},
			{Source: done, Event: retry, Target: done, Actions: []string{post}},
			{Source: done, Event: confirm, Target: done, Actions: []string{}},
		},
	}
}

const revocationPhases = `{"phases":[
	{"action":"notify","phase":"afterCommit"},
	{"action":"Invalidate","phase":"transactional"}
]}`

func TestRenderLeanExecutor(t *testing.T) {
	source, contract, proofs, err := renderLeanExecutor(leanRevocation(), []byte(revocationPhases))
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{
		"namespace Access", "| .Invalidate => .LocalInvalidate", "| .notify => .Externalnotify",
		"| .Live, .revoke => (.cons .Invalidate (.cons .Invalidate .nil))",
		"| .Live, .revoke => (.cons .notify (.cons .notify .nil))",
		"| .done, .Retry => (.cons .notify .nil)",
		"def releaseActions",
	} {
		if !bytes.Contains(source, []byte(fragment)) {
			t.Errorf("missing %q in %s", fragment, source)
		}
	}
	if bytes.Contains(source, []byte("openResult")) || bytes.Contains(source, []byte("def stepResult")) {
		t.Fatal("flat executor added startup work or replaced stepResult")
	}
	if !bytes.HasPrefix(contract, []byte("import Access\n\nnamespace AccessContract\n")) ||
		!bytes.Contains(contract, []byte("(r.target, r.effects) = step r.before r.request.command")) ||
		!bytes.HasPrefix(proofs, []byte("import AccessExecutorContract\n\nnamespace AccessProofs\n")) ||
		bytes.Contains(proofs, []byte("allPairs")) {
		t.Fatal("executor must refer to the existing Lean step independently of imported table proofs")
	}

	for _, pair := range executorClaims {
		if !bytes.Contains(contract, []byte("def "+pair[1]+" : Prop")) ||
			!bytes.Contains(proofs, []byte("theorem "+pair[0]+" : "+pair[1]+" :=")) {
			t.Errorf("missing executor declaration %s or proof %s", pair[1], pair[0])
		}
	}

	// The shared Go importer must still escape labels and compare receipts
	// with the separately declared table after rendering a native executor.
	var m leanExecutorModel
	if err := m.load(leanRevocation(), []byte(revocationPhases)); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	for _, name := range []string{"executor-source", "receipt-contract", "receipt-proofs"} {
		if err := goTableTemplates.ExecuteTemplate(&b, name, m.checkedTable); err != nil {
			t.Fatal(err)
		}
	}
	for _, fragment := range []string{"namespace GoAccess", ".Raw_Invalidate", ".Notify", "expected (label s)", "allPairs s q.command"} {
		if !strings.Contains(b.String(), fragment) {
			t.Errorf("Go importer lost %q", fragment)
		}
	}
}

func TestRenderLeanExecutorRejectsInvalidPhases(t *testing.T) {
	for _, tc := range []struct{ name, phases, want string }{
		{"missing", `{"phases":[{"action":"Invalidate","phase":"transactional"}]}`, `missing phase for action "notify"`},
		{"wrong case", strings.Replace(revocationPhases, "notify", "Notify", 1), `phase for unknown action "Notify"`},
		{"unknown phase", strings.Replace(revocationPhases, "afterCommit", "later", 1), `unknown phase "later"`},
		{"duplicate", strings.Replace(revocationPhases, "Invalidate", "notify", 1), `duplicate phase for action "notify"`},
		{"order", `{"phases":[{"action":"Invalidate","phase":"afterCommit"},{"action":"notify","phase":"transactional"}]}`, `"Live" on "revoke": transactional action "notify" at occurrence 3`},
		{"extra member", `{"phases":[],"extra":true}`, "executor phases:"},
		{"repeated member", `{"phases":[], "phases":[]}`, "executor phases:"},
		{"trailing value", revocationPhases + "{}", "executor phases:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source, contract, proofs, err := renderLeanExecutor(leanRevocation(), []byte(tc.phases))
			if err == nil || !strings.Contains(err.Error(), tc.want) || source != nil || contract != nil || proofs != nil {
				t.Fatalf("got %v, want %q and no output", err, tc.want)
			}
		})
	}
}

func TestRenderLeanExecutorChecksUnusedConstructors(t *testing.T) {
	for _, tc := range []struct{ id, want string }{
		{"Access.Action.Unused", `missing phase for action "Unused"`},
		{"Foreign.Action.Unused", "invalid Action ID"},
		{"Access.Action.Nested.Name", "invalid Lean Action constructor"},
	} {
		table := leanRevocation()
		table.Actions = append(table.Actions, tc.id)
		_, _, _, err := renderLeanExecutor(table, []byte(revocationPhases))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.id, err, tc.want)
		}
	}
}
