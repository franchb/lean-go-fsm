package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/gotable"
)

func TestExecutorRequiresCompleteContract(t *testing.T) {
	var model checkedTable
	model.Name = "Sample"
	var b bytes.Buffer
	render := func() contract {
		t.Helper()
		b.Reset()
		if err := goTableTemplates.ExecuteTemplate(&b, "contract.json.tmpl", model); err != nil {
			t.Fatal(err)
		}
		var c contract
		if err := json.Unmarshal(b.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	legacy := render()
	if err := legacy.checkExecutor(); err != nil || legacy.executor != noExecutor || slices.Contains(legacy.Roots, "GoSample.handlerFor") {
		t.Fatal(err, legacy)
	}
	model.Executor = &gotable.Executor[string]{}
	c := render()
	if err := c.checkExecutor(); err != nil || c.executor != flatExecutor {
		t.Fatal(err, c.executor)
	}
	c.Roots = append(c.Roots, "GoSample.inState")
	if err := c.checkExecutor(); err != nil || c.executor != flatExecutor {
		t.Fatal(err, c.executor)
	}
	// Either side of a lifecycle pair conflicts with an event-only contract.
	for _, mark := range []proofClaim{
		{Theorem: "GoSampleProofs.chartStart", Expected: "Domain.weaker"},
		{Theorem: "Domain.other", Expected: "GoSampleContract.lifecyclePlans"},
	} {
		bad := c
		bad.Claims = append(slices.Clone(c.Claims), mark)
		if err := bad.checkExecutor(); err == nil || !strings.Contains(err.Error(), "openResult") || bad.executor != noExecutor {
			t.Fatalf("accepted conflicting chart claim %+v: %v", mark, err)
		}
	}
	stripped := c
	stripped.Roots = legacy.Roots
	if err := stripped.checkExecutor(); err == nil || !strings.Contains(err.Error(), "handlerFor") {
		t.Fatalf("accepted executor claims without roots: %v", err)
	}
	for _, name := range []string{"transactionalActions", "externalActions", "handlerFor", "releaseActions", "enabled"} {
		bad := c
		bad.Roots = slices.DeleteFunc(slices.Clone(c.Roots), func(s string) bool { return s == "GoSample."+name })
		if err := bad.checkExecutor(); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatal(name, err)
		}
	}
	for i, pair := range c.Claims {
		if slices.Contains(legacy.Claims, pair) {
			continue
		}
		bad := c
		bad.Claims = slices.Delete(slices.Clone(c.Claims), i, i+1)
		if err := bad.checkExecutor(); err == nil {
			t.Fatal(pair)
		}
	}
	c.Roots = append(c.Roots, "GoSample.stepInput")
	if err := c.checkExecutor(); err == nil || !strings.Contains(err.Error(), "stepInput") {
		t.Fatal(err)
	}
}

func TestExecutorBindings(t *testing.T) {
	actions := nativeSum{Constructors: map[string]string{"M.Action.PostID": "ActionPostID", "M.Action.PostId": "ActionPostID2"}}
	handlers := nativeSum{Constructors: map[string]string{"M.EffectHandler.LocalPostID": "EffectHandlerLocalPostID", "M.EffectHandler.ExternalPostId": "EffectHandlerExternalPostID"}}
	var api executorAPI
	if err := api.bind("M", actions, handlers); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(api.Local, []handlerBinding{{"PostID", "EffectHandlerLocalPostID"}}) ||
		!slices.Equal(api.External, []handlerBinding{{"PostID2", "EffectHandlerExternalPostID"}}) {
		t.Fatal(api)
	}
	handlers.Constructors["M.EffectHandler.ExternalPostID"] = "EffectHandlerExternalPostID2"
	if err := api.bind("M", actions, handlers); err == nil {
		t.Fatal("accepted extra handler")
	}
	delete(handlers.Constructors, "M.EffectHandler.ExternalPostId")
	if err := api.bind("M", actions, handlers); err == nil {
		t.Fatal("accepted missing or repeated handler")
	}
	actions.As = map[string]string{"M.Action.PostId": "AsPostID2"}
	if err := api.bind("M", actions, handlers); err == nil || !strings.Contains(err.Error(), "nullary") {
		t.Fatal(err)
	}
}

func TestExecutorRequiresCombinedOutcomeProofs(t *testing.T) {
	var model checkedTable
	model.Name = "Sample"
	model.Executor = &gotable.Executor[string]{}
	model.Outcomes = []gotable.Outcome[string, string]{{Source: "ready", Event: "book", Result: "SoldOut"}}
	requireExecutorProofs(t, model, "checkOutcomeExecutions", "coverOutcomeExecutions")
}

func TestTypedExecutorRequiresCommandProofs(t *testing.T) {
	type value = gotable.Tuple[string, uint64]
	active := value{Kind: "active", Values: []uint64{1, 1}}
	chart := gotable.TupleSpec{
		Name: "Upload", Fields: []string{"part", "attempt"}, Initial: active, Configs: []value{active},
		Inputs: []value{{Kind: "queue", Values: []uint64{1, 2}}}, Actions: []string{"save"},
		Bindings: []gotable.TupleBinding[string]{{Action: "save", Phase: gotable.Transactional, Source: gotable.CaptureInput}},
		Rows: []gotable.TupleRule[string, string, string, uint64]{
			{Source: "active", Event: "queue", Target: "active", When: []gotable.Compare{gotable.Any, gotable.Any}, Actions: []string{"save"}},
		},
	}
	table, err := chart.Table()
	if err != nil {
		t.Fatal(err)
	}
	requireExecutorProofs(t, checkedTable{Table: table}, "tupleDispatch", "namedRoundtrip", "captureAtDispatch",
		"retainCaptured", "distinguishInputs", "reconcileTyped")
}

func requireExecutorProofs(t *testing.T, model checkedTable, names ...string) {
	t.Helper()
	var out bytes.Buffer
	if err := goTableTemplates.ExecuteTemplate(&out, "contract.json.tmpl", model); err != nil {
		t.Fatal(err)
	}
	var c contract
	if err := json.Unmarshal(out.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	if err := c.checkExecutor(); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		bad := c
		bad.Claims = slices.DeleteFunc(slices.Clone(c.Claims), func(claim proofClaim) bool { return claim.Theorem == c.Module+"Proofs."+name })
		if err := bad.checkExecutor(); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatal(name, err)
		}
	}
}

func TestEventOnlyEffectPlans(t *testing.T) {
	type row = gotable.Row[string, string, string]
	first := row{Source: "new", Event: "queue", Actions: []string{"notify", "notify"}}
	second := row{Source: "retry", Event: "queue", Actions: []string{"notify", "notify"}}
	for _, tc := range []struct {
		rows    []row
		byEvent bool
	}{
		{[]row{first, second}, true},
		{[]row{first}, false},
		{[]row{first, {Source: "retry", Event: "queue", Actions: []string{"notify"}}}, false},
		{[]row{first, {Source: "retry", Event: "other", Actions: first.Actions}}, false},
	} {
		plan := effectPlan{Rows: slices.Clone(tc.rows)}
		plan.groupEvents(2)
		if plan.ByEvent != tc.byEvent || tc.byEvent && len(plan.Rows) != 1 || !tc.byEvent && len(plan.Rows) != len(tc.rows) {
			t.Fatalf("rows %v, got %+v", tc.rows, plan)
		}
	}
}

func TestDomainClaimNamesDoNotSelectExecutor(t *testing.T) {
	c := contract{
		Module: "Order",
		Roots:  []string{"Order.stepResult", "Order.inState", "Order.startResult"},
		Claims: []proofClaim{
			{"OrderProofs.replayCommits", "OrderContract.domainReplay"},
			{"OrderProofs.domainBinding", "OrderContract.handlerAgreement"},
			{"OrderProofs.openChart", "OrderContract.domainOpen"},
			{"OrderProofs.domainStart", "OrderContract.startupDispatch"},
		},
	}
	if err := c.checkExecutor(); err != nil || c.executor != noExecutor {
		t.Fatalf("domain claims selected an executor: %v, %v", c.executor, err)
	}
}
