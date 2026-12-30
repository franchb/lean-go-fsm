package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/franchb/lean-go-fsm/gotable"
)

func TestSubchartExecutorContract(t *testing.T) {
	var model checkedTable
	model.Name = "Session"
	model.Calls = &gotable.CallSpec{}
	model.Executor = &gotable.Executor[string]{}
	requireExecutorProofs(t, model, "validChart", "callSteps", "callRuns", "splitCallPlans", "childFirst", "dispatchCall")
	render := func() contract {
		t.Helper()
		var b bytes.Buffer
		if err := goTableTemplates.ExecuteTemplate(&b, "contract.json.tmpl", model); err != nil {
			t.Fatal(err)
		}
		var c contract
		if err := json.Unmarshal(b.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := render()
	if err := c.checkExecutor(); err != nil || c.executor != callExecutor {
		t.Fatal(c.executor, err)
	}
	c.Roots = append(c.Roots, "GoSession.openResult")
	if err := c.checkExecutor(); err == nil || c.executor != noExecutor {
		t.Fatal("accepted hybrid executor", err)
	}
	model.Executor = nil
	plain := render()
	if err := plain.checkExecutor(); err != nil || plain.executor != noExecutor {
		t.Fatal(plain.executor, err)
	}
}
