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

// A partial extraction must never silently drop a phase or fall back to Step.
func (c contract) checkExecutor() error {
	roots, _ := c.operations()
	required := []string{"handlerFor", "transactionalActions", "externalActions", "releaseActions"}
	startup := []string{"openResult", "transactionalStartup", "externalStartup"}
	present := func(name string) bool { return roots[name] }
	if !slices.ContainsFunc(required, present) && !slices.ContainsFunc(startup, present) {
		return nil
	}
	if roots["inState"] || slices.ContainsFunc(startup, present) {
		required = append(required, "inState", "initialState", "startResult")
		required = append(required, startup...)
	}
	for _, name := range append(required, "enabled") {
		if !roots[name] {
			return fmt.Errorf("executor requires the %s root", name)
		}
	}
	for _, name := range []string{"stepInput", "stepTrigger", "vetoDecision", "bindEffect"} {
		if roots[name] {
			return fmt.Errorf("executor does not support %s", name)
		}
	}
	return c.checkExecutorClaims()
}

func (c contract) checkExecutorClaims() error {
	claims := [][2]string{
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
		{"retainPending", "pendingAgreement"},
		{"preserveOperations", "uniqueOperations"},
	}
	roots, _ := c.operations()
	if roots["inState"] {
		claims = append(claims, [][2]string{
			{"validChart", "chartStructure"}, {"chartStart", "chartStartup"},
			{"chartSteps", "chartDispatch"}, {"chartRuns", "chartTraces"},
			{"splitLifecycle", "lifecyclePlans"}, {"openChart", "startupPlans"},
			{"dispatchStartup", "startupDispatch"},
		}...)
	}
	if slices.ContainsFunc(c.Claims, func(p proofClaim) bool {
		return p.Theorem == c.Module+"Proofs.tupleDispatch" || p.Theorem == c.Module+"Proofs.namedRoundtrip"
	}) {
		claims = append(claims, [2]string{"captureAtDispatch", "captureAgreement"}, [2]string{"retainCaptured", "captureStability"})
	}
	if roots["outcomeFor"] {
		claims = append(claims, [2]string{"checkOutcomeExecutions", "outcomeExecutionAgreement"}, [2]string{"coverOutcomeExecutions", "outcomeExecutionCoverage"})
	}
	for _, claim := range claims {
		if !slices.ContainsFunc(c.Claims, func(pair proofClaim) bool {
			return pair.Theorem == c.Module+"Proofs."+claim[0] && pair.Expected == c.Module+"Contract."+claim[1]
		}) {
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

func writeExecutor(stage, path, module string, roots map[string]bool) error {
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
	api := executorAPI{Package: machinePackage(module), Native: path + "/internal/native", Outcomes: roots["outcomeFor"], Chart: roots["inState"]}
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
