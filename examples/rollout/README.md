# Rollout readiness

A Go controller can observe that a pod’s containers are ready before its load-balancer target passes a health check. Either observation may arrive first when a controller resumes watching. Kubernetes evaluates container readiness together with any configured readiness gates. The AWS Load Balancer Controller publishes a gate for target health. [Kubernetes pod readiness](https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle/#pod-readiness-gate) · [AWS target-health readiness gates](https://kubernetes-sigs.github.io/aws-load-balancer-controller/latest/deploy/pod_readiness_gate/)

The model tracks the latest accepted observations for **one pod and one target**. Missing observations start negative. Each changed observation emits a component action. When the change also makes the pod ready or clears readiness, the step appends a second action. A duplicate observation emits nothing.

| Starting state | Event | Next state | Actions in order |
| --- | --- | --- | --- |
| NeitherReady | ContainersReady | ContainersOnly | ContainersChanged |
| ContainersOnly | TargetHealthy | BothReady | TargetChanged, BecameReady |
| BothReady, restored | TargetHealthy | BothReady | (none) |
| BothReady | TargetUnhealthy | ContainersOnly | TargetChanged, LostReady |
| ContainersOnly | TargetHealthy | BothReady | TargetChanged, BecameReady |

```go
state, actions := rollout.Step(savedState, observation)
ready := rollout.InState(state, rollout.NodeBothReady())
```

Persist the returned state and any actions that still need delivery. The v1 state snapshot uses the same four pair-state IDs as alpha.9. The next step reads readiness directly from the restored pair. The caller identifies the pod and target, handles watch versions and relists, serializes observations, and executes the returned actions.

The Lean model combines the two condition machines and observes the predicate that both are up. The proof contract connects the specialized run to that model, proves both independent component runs and identifies every readiness crossing and its position after component actions. The Go consumer exercises both observation orders, partial and fully ready restores, duplicate events, revocation and recovery. [Lean model](source/Rollout.lean) · [Proof contract](proof-contract.json) · [Go consumer](../../tests/consumer/rollout_test.go)
