package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"go/format"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/template"
)

//go:embed executor.go.tmpl
var executorSource string

//go:embed durable.go.tmpl
var durableSource string

//go:embed receipt.go.tmpl
var receiptSource string

var executorTemplate = template.Must(template.New("executor").Parse(executorSource + durableSource + receiptSource))

// Even a contract stripped of every chart root and proof cannot hide
// declarations in the elaborated machine. Check before emitting flat Go.
//
//go:embed check_flat_source.lean.tmpl
var checkFlatSource string

type executorMode uint8

const (
	noExecutor executorMode = iota
	flatExecutor
	callExecutor
	chartExecutor
)

var executorRoots = []string{"handlerFor", "transactionalActions", "externalActions", "releaseActions"}
var startupRoots = []string{"openResult", "transactionalStartup", "externalStartup"}

var executorClaims = [][2]string{
	{"bindHandlers", "handlerAgreement"}, {"splitPlans", "executionPlans"},
	{"releaseOnCommit", "commitGate"}, {"dispatchInOrder", "orderedDispatch"},
	{"discardRolledBack", "retryIsolation"},
	{"stageOnCommit", "durableStaging"},
	{"acknowledgeHead", "exactAcknowledgement"},
	{"preservePending", "orderedRecovery"},
	{"matchReceipt", "receiptAgreement"},
	{"reconcileCommand", "reconciliation"},
	{"retainDecision", "singleDecision"},
	{"replayCommits", "committedReplay"},
	{"commitBoundary", "committedBoundary"},
	{"strictRedelivery", "redeliveryAgreement"},
	{"strictFreshReplay", "freshReplayAgreement"},
	{"retainPending", "pendingAgreement"},
	{"preserveOperations", "uniqueOperations"},
	{"journal_in_order", "journalOrder"},
	{"journal_isolation", "journalIsolation"},
	{"replayPages", "pagedReplay"},
}

var treeClaim = [2]string{"validChart", "chartStructure"}

var hierarchyClaims = [][2]string{
	{"chartStart", "chartStartup"}, {"chartSteps", "chartDispatch"}, {"chartRuns", "chartTraces"},
}

var chartClaims = append([][2]string{treeClaim}, hierarchyClaims...)

var callClaims = [][2]string{
	{"callSteps", "callAgreement"}, {"callRuns", "callTraces"},
	{"splitCallPlans", "inlinedPlans"}, {"childFirst", "childPriority"},
	{"dispatchCall", "callDispatch"},
}

var startupClaims = [][2]string{
	{"splitLifecycle", "lifecyclePlans"}, {"openChart", "startupPlans"},
	{"dispatchStartup", "startupDispatch"}, {"preserveLifecycle", "lifecycleReplay"},
	{"openOnce", "creationBoundary"}, {"orderedStartup", "startupOrder"},
}

func (c contract) hasClaim(pair [2]string) bool {
	return slices.Contains(c.Claims, proofClaim{
		Theorem:  c.Module + "Proofs." + pair[0],
		Expected: c.Module + "Contract." + pair[1],
	})
}

// Once the executor is selected, either half of a lifecycle claim is
// evidence of chart intent. Validation below requires the exact pair.
func (c contract) mentionsClaim(pairs [][2]string) bool {
	for _, pair := range pairs {
		for _, claim := range c.Claims {
			if claim.Theorem == c.Module+"Proofs."+pair[0] || claim.Expected == c.Module+"Contract."+pair[1] {
				return true
			}
		}
	}
	return false
}

// Membership and startResult are ordinary flat exports too. A chart may
// omit the executor entirely, but its executor must include all startup
// roots and proofs. Keep the validated mode for Go rendering.
func (c *contract) checkExecutor() error {
	c.executor = noExecutor
	roots, _ := c.operations()
	present := func(name string) bool { return roots[name] }
	// A domain theorem can share a name with an executor theorem. In the
	// absence of roots, require a complete pair as evidence of an executor.
	startup := slices.ContainsFunc(startupRoots, present)
	if !startup && !slices.ContainsFunc(executorRoots, present) &&
		!slices.ContainsFunc(executorClaims, c.hasClaim) && !slices.ContainsFunc(startupClaims, c.hasClaim) {
		return nil
	}
	mode := flatExecutor
	required := append(slices.Clone(executorRoots), "enabled")
	claims := slices.Clone(executorClaims)
	// Composed machines start in the flat parent. They share the tree
	// proof with charts, but enter the child only on a call event.
	if c.mentionsClaim(callClaims) {
		if startup || c.mentionsClaim(startupClaims) || c.mentionsClaim(hierarchyClaims) {
			return fmt.Errorf("subchart executor conflicts with chart startup or dispatch claims")
		}
		mode = callExecutor
		required = append(required, "initialState", "startResult")
		claims = append(claims, treeClaim)
		claims = append(claims, callClaims...)
	} else if startup || c.mentionsClaim(startupClaims) || c.mentionsClaim(chartClaims) {
		mode = chartExecutor
		required = append(required, "inState", "initialState", "startResult")
		required = append(required, startupRoots...)
		claims = append(claims, chartClaims...)
		claims = append(claims, startupClaims...)
	}
	for _, name := range required {
		if !roots[name] {
			return fmt.Errorf("executor requires the %s root", name)
		}
	}
	for _, name := range []string{"stepInput", "stepTrigger", "vetoDecision", "bindEffect"} {
		if roots[name] {
			return fmt.Errorf("executor does not support %s", name)
		}
	}
	if err := c.checkExecutorClaims(roots, claims); err != nil {
		return err
	}
	c.executor = mode
	return nil
}

var guardPayloadClaims = [][2]string{
	{"bindGuardPayload", "guardProjectionAgreement"},
	{"selectGuardPayload", "guardPayloadSelection"},
	{"retainGuardPayload", "guardCaptureStability"},
}

var typedExecutorClaims = [][2]string{
	{"tupleDispatch", "tupleAgreement"}, {"namedRoundtrip", "namedCodec"},
	{"captureAtDispatch", "captureAgreement"}, {"retainCaptured", "captureStability"},
	{"distinguishInputs", "canonicalInputs"}, {"reconcileTyped", "typedReconciliation"},
}

func (c contract) checkExecutorClaims(roots map[string]bool, claims [][2]string) error {
	if c.mentionsClaim(guardPayloadClaims) {
		claims = append(claims, guardPayloadClaims...)
	}
	if c.mentionsClaim(typedExecutorClaims) {
		claims = append(claims, typedExecutorClaims...)
	}
	if roots["outcomeFor"] {
		claims = append(claims, [2]string{"checkOutcomeExecutions", "outcomeExecutionAgreement"}, [2]string{"coverOutcomeExecutions", "outcomeExecutionCoverage"})
	}
	for _, claim := range claims {
		if !c.hasClaim(claim) {
			return fmt.Errorf("executor requires the %s proof of %s", claim[0], claim[1])
		}
	}
	return nil
}

type handlerBinding struct {
	Method, Constructor string
}

type executorAPI struct {
	Package, Native string
	Outcomes, Chart bool
	StateNames      []string
	Local, External []handlerBinding
}

type nativeSum struct {
	Constructors map[string]string
	As           map[string]string
}

// Join on Lean constructor identities. The native generator can allocate
// different suffixes to action and handler names with the same Go spelling.
func (api *executorAPI) bind(module string, actions, handlers nativeSum) error {
	if len(actions.As) != 0 || len(handlers.As) != 0 {
		return fmt.Errorf("executor requires nullary action and handler constructors")
	}
	if len(actions.Constructors) == 0 || len(actions.Constructors) != len(handlers.Constructors) {
		return fmt.Errorf("expected one handler per action")
	}
	actionPrefix, handlerPrefix := module+".Action.", module+".EffectHandler."
	for _, key := range slices.Sorted(maps.Keys(actions.Constructors)) {
		name := strings.TrimPrefix(key, actionPrefix)
		method := strings.TrimPrefix(actions.Constructors[key], "Action")
		if !token.IsExported(method) {
			return fmt.Errorf("unsupported action constructor %q", key)
		}
		local := handlers.Constructors[handlerPrefix+"Local"+name]
		external := handlers.Constructors[handlerPrefix+"External"+name]
		switch {
		case local != "" && external == "":
			api.Local = append(api.Local, handlerBinding{method, local})
		case external != "" && local == "":
			api.External = append(api.External, handlerBinding{method, external})
		case len(actions.Constructors) == 1 && name == "NoAction" && handlers.Constructors[handlerPrefix+"NoAction"] != "":
			// The DSL represents the empty alphabet by one unreachable tag.
		default:
			return fmt.Errorf("missing or duplicate handler for %s", key)
		}
	}
	return nil
}

type dispatchPhase struct {
	Kind, Phase string
	Methods     []handlerBinding
}

func (api executorAPI) Phases() []dispatchPhase {
	return []dispatchPhase{{"Local", "transactional", api.Local}, {"External", "afterCommit", api.External}}
}

func writeExecutor(stage, path, module string, mode executorMode, outcomes bool, states []string) error {
	var manifest struct {
		API struct{ Types map[string]nativeSum } `json:"go_api"`
	}
	data, err := os.ReadFile(filepath.Join(stage, "internal", "native", "manifest.json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return err
	}
	api := executorAPI{StateNames: states, Package: machinePackage(module), Native: path + "/internal/native", Outcomes: outcomes, Chart: mode == chartExecutor}
	if err := api.bind(module, manifest.API.Types[module+".Action"], manifest.API.Types[module+".EffectHandler"]); err != nil {
		return err
	}
	var src bytes.Buffer
	if err := executorTemplate.Execute(&src, api); err != nil {
		return err
	}
	b, err := format.Source(src.Bytes())
	if err != nil {
		return fmt.Errorf("executor: %w", err)
	}
	return os.WriteFile(filepath.Join(stage, "executor.go"), b, 0644)
}
