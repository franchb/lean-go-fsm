# Rollout readiness

A Go controller can observe that a pod’s containers are ready before its load-balancer target passes a health check. Either observation may arrive first when a controller resumes watching. Kubernetes evaluates container readiness together with any configured readiness gates. The AWS Load Balancer Controller publishes a gate for target health. [Kubernetes pod readiness](https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle/#pod-readiness-gate) · [AWS target-health readiness gates](https://kubernetes-sigs.github.io/aws-load-balancer-controller/latest/deploy/pod_readiness_gate/)

The model tracks the latest accepted observations for **one pod and one target**. Missing observations start negative. Pass an independent observation when a single condition was sampled. When one Pod object supplies both readings, pass one of `EventObserveNeitherReady()`, `EventObserveContainersOnly()`, `EventObserveTargetOnly()` or `EventObserveBothReady()` to `Step`. A client-go informer can combine several changes in a single update. [client-go update semantics](https://pkg.go.dev/k8s.io/client-go/tools/cache#ResourceEventHandler)

Each changed component emits one action, containers first and target second. A readiness change appends one more action. A duplicate observation emits nothing.

| Starting state | Event | Next state | Actions in order |
| --- | --- | --- | --- |
| NeitherReady | ContainersReady | ContainersOnly | ContainersChanged |
| ContainersOnly | TargetHealthy | BothReady | TargetChanged, BecameReady |
| BothReady, restored | TargetHealthy | BothReady | (none) |
| BothReady | TargetUnhealthy | ContainersOnly | TargetChanged, LostReady |
| ContainersOnly | TargetHealthy | BothReady | TargetChanged, BecameReady |

An alpha.10 snapshot can resume directly with a whole Pod observation. From `ContainersOnly`, these three calls exercise a swap in which both readings changed, a replay and a genuine readiness change.

| Restored or previous state | Event | Next state | Actions in order |
| --- | --- | --- | --- |
| ContainersOnly | ObserveTargetOnly | TargetOnly | ContainersChanged, TargetChanged |
| TargetOnly | ObserveTargetOnly | TargetOnly | (none) |
| TargetOnly | ObserveBothReady | BothReady | ContainersChanged, BecameReady |

```go
state, actions := rollout.Step(savedState, observation)
ready := rollout.InState(state, rollout.NodeBothReady())
```

Persist the returned state and any actions that still need delivery. The four monitoring configurations retain their alpha.9 v1 snapshot IDs. A rollout that has exited monitoring uses the additional `Aborted` ID. The next step reads readiness directly from the restored pair. The caller identifies the pod and target, handles watch versions and relists, serializes observations, and executes the returned actions.

The Lean model uses `syncProduct` to update both conditions and samples readiness once across that step. The proof contract connects the specialized run to that model, proves both independent component runs and identifies every readiness crossing and its position after component actions. The Go consumer exercises both observation orders, partial and fully ready restores, duplicate events, revocation and recovery. [Lean model](source/Rollout.lean) · [Proof contract](proof-contract.json) · [Go consumer](../../tests/consumer/rollout_test.go)

## Resolve an abort and promotion in one observation

A deployment review reports a healthy target and requests promotion when that reading makes the rollout ready. A review can also carry an abort from the container safety monitor. Pass both facts to one `Step` call so both regions evaluate the same saved configuration.

| Restored state | Observation | Next state | Actions in emission order |
| --- | --- | --- | --- |
| ContainersOnly | ReviewHealthyTarget | BothReady | TargetChanged, BecameReady, Promote |
| ContainersOnly | ReviewHealthyTargetAndAbort | Aborted | ExitContainers, ExitTarget, ExitMonitoring, AbortRollout |

```go
var state rollout.State
if err := json.Unmarshal(snapshot, &state); err != nil {
    return err
}
next, actions := rollout.Step(state, rollout.EventReviewHealthyTargetAndAbort())
```

The abort exits both active leaves and their common `Monitoring` parent. Each local update exits only its own leaf. The declared priority is abort, target update, container update. The resolver accepts candidates in that order when their exit sets are disjoint from every earlier winner. Independent updates publish container actions first, then target actions, then the readiness crossing. A winning abort publishes both child exits in declaration order, the parent exit, and the abort command. The terminal state handles no further events.

Lean checks the legal node memberships of every next state and proves that every permutation of region discovery yields the same public state and ordered actions. The original eight health observations still agree with the synchronized product for arbitrary observation sequences. The separate Go module tests promotion and abort from the same alpha.10 snapshot. Run `go -C tests/consumer test -run TestRolloutRestoredCompetingTransitions -v` from the repository root. [Resolver](../../Lean/LeanGoFsm/Regions.lean) · [Lean proofs](proof/RolloutProofs.lean) · [Go test](../../tests/consumer/rollout_test.go)

## Explain a rollout review

Call `Explain` with the restored state and the review event. Its candidates are the enabled handlers in priority order. A candidate with a conflict identifies the earlier winner and the shared exit. Emissions follow execution order, which can differ from handler priority.

```go
report := rollout.Explain(state, rollout.EventReviewHealthyTargetAndAbort())
for _, candidate := range report.Candidates {
    if conflict := candidate.Conflict; conflict != nil {
        fmt.Printf("%s lost to %s at %s\n", candidate.Handler, conflict.Winner, conflict.SharedExit)
    }
}
next, actions := report.Result()
```

| Review from `ContainersOnly` | Candidates in priority order | Action origins in execution order |
| --- | --- | --- |
| Healthy target and abort | `Abort` wins. `UpdateTarget` also wants to exit `TargetDown` and loses. | Exit → `ExitContainers`, `ExitTarget`, `ExitMonitoring`. Transition → `AbortRollout`. |
| Healthy target | `UpdateTarget` wins. | Transition → `TargetChanged`. Predicate crossing → `BecameReady`. Transition → `Promote`. |

To generate this operation for another finite chart, import `LeanGoFsm.Explanation` and supply one `Explanation.Row` per state and event. Tag each emission at its source with `Exit`, `Transition`, `Entry`, or `Predicate`. After `specialize_fsm`, declare `specialize_explanations MyChart handlers [HandlerA, HandlerB] from rows` and select `MyChart.explainResult` in the proof contract. Lean rejects rows whose final state or ordered actions differ from `step`. Use `Regions.explain` with the declared priority and exit sets to obtain conflict witnesses. Rollout's contract also checks that the public handler IDs, shared nodes and action origins match the regional model. [Rollout source](source/Rollout.lean) · [Proof contract](proof/RolloutContract.lean)
