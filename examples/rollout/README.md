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

Persist the returned state and any actions that still need delivery. The v1 state snapshot uses the same four pair-state IDs as alpha.9. The next step reads readiness directly from the restored pair. The caller identifies the pod and target, handles watch versions and relists, serializes observations, and executes the returned actions.

The Lean model uses `syncProduct` to update both conditions and samples readiness once across that step. The proof contract connects the specialized run to that model, proves both independent component runs and identifies every readiness crossing and its position after component actions. The Go consumer exercises both observation orders, partial and fully ready restores, duplicate events, revocation and recovery. [Lean model](source/Rollout.lean) · [Proof contract](proof-contract.json) · [Go consumer](../../tests/consumer/rollout_test.go)
