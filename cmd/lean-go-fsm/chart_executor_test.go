package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/gotable"
)

func TestChartExecutorContract(t *testing.T) {
	chart := gotable.Chart[string, string, string]{
		Name: "Sample", Initial: "s", Actions: []string{"save", "send"}, Events: []string{"e"},
		Nodes: []gotable.Node[string, string]{{ID: "s", Entry: []string{"save", "save", "send", "send"}}},
		Executor: &gotable.Executor[string]{Phases: []gotable.ActionPhase[string]{
			{Action: "send", Phase: gotable.AfterCommit}, {Action: "save", Phase: gotable.Transactional},
		}},
	}
	table, err := chart.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	model := checkedTable{Table: table}
	render := func(name string) []byte {
		t.Helper()
		var b bytes.Buffer
		if err := goTableTemplates.ExecuteTemplate(&b, name, model); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	var c contract
	if err := json.Unmarshal(render("contract.json.tmpl"), &c); err != nil {
		t.Fatal(err)
	}
	if err := c.checkExecutor(); err != nil || c.executor != chartExecutor {
		t.Fatal(err, c.executor)
	}
	// Removing even the entire startup export must not select flat dispatch.
	stripped := c
	stripped.Roots = slices.DeleteFunc(slices.Clone(c.Roots), func(root string) bool {
		return root == "GoSample.openResult" || root == "GoSample.transactionalStartup" || root == "GoSample.externalStartup"
	})
	if err := stripped.checkExecutor(); err == nil || !strings.Contains(err.Error(), "openResult") || stripped.executor != noExecutor {
		t.Fatalf("accepted chart without startup roots: %v", err)
	}
	// A chart without an executor has chart proofs but no lifecycle plans.
	plain := model
	plain.Executor = nil
	var data bytes.Buffer
	if err := goTableTemplates.ExecuteTemplate(&data, "contract.json.tmpl", plain); err != nil {
		t.Fatal(err)
	}
	var chartOnly contract
	if err := json.Unmarshal(data.Bytes(), &chartOnly); err != nil {
		t.Fatal(err)
	}
	if err := chartOnly.checkExecutor(); err != nil || chartOnly.executor != noExecutor {
		t.Fatalf("plain chart selected an executor: %v", err)
	}
	for _, name := range []string{"inState", "initialState", "startResult", "openResult", "transactionalStartup", "externalStartup"} {
		bad := c
		bad.Roots = slices.DeleteFunc(slices.Clone(c.Roots), func(s string) bool { return s == "GoSample."+name })
		if err := bad.checkExecutor(); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatal(name, err)
		}
	}
	for _, name := range []string{"validChart", "chartStart", "chartSteps", "chartRuns", "splitLifecycle", "openChart", "dispatchStartup", "preserveLifecycle", "openOnce", "orderedStartup"} {
		bad := c
		bad.Claims = slices.DeleteFunc(slices.Clone(c.Claims), func(p proofClaim) bool { return p.Theorem == "GoSampleProofs."+name })
		if err := bad.checkExecutor(); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatal(name, err)
		}
	}
	source := string(render("source.lean.tmpl"))
	for _, want := range []string{"if fresh then startResult else ⟨saved, .nil⟩",
		"if fresh then (.cons .Save (.cons .Save .nil)) else .nil",
		"if fresh then (.cons .Send (.cons .Send .nil)) else .nil"} {
		if !strings.Contains(source, want) {
			t.Fatal(source)
		}
	}
}
