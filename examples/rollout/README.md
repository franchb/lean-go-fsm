# Rollout readiness

A Go controller can observe that a pod’s containers are ready before its load-balancer target passes a health check. The reverse observation order is possible when a controller resumes watching. Kubernetes evaluates container readiness together with any configured readiness gates. The AWS Load Balancer Controller publishes a gate for target health. [Kubernetes pod readiness](https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle/#pod-readiness-gate) · [AWS target-health readiness gates](https://kubernetes-sigs.github.io/aws-load-balancer-controller/latest/deploy/pod_readiness_gate/)

This example tracks the latest accepted observations for **one pod and one target**. The caller identifies the pod and target, handles watch versions and relists, serializes observations, and persists the returned state. It can use `InState(state, NodeBothReady())` to decide whether both observations are positive. Missing observations start negative.

```go
state := rollout.Initial()
state, actions := rollout.Step(state, rollout.EventContainersReady())
// actions contains ContainersChanged. Save state as one JSON control snapshot.
state, actions = rollout.Step(state, rollout.EventTargetHealthy())
// actions contains TargetChanged.
ready := rollout.InState(state, rollout.NodeBothReady())
```

Each observation updates its own condition. A changed condition emits one action identifying the source. A duplicate emits nothing. Revoking either observation clears readiness. The [source](source/Rollout.lean) composes the condition machine twice, gives each event and action its own tag, and assigns stable names to the four possible pairs.

The [proof contract](proof-contract.json) binds the initial pair, the full ordered run, both independent component runs, and the readiness predicate to the specialized machine. The [Go consumer](../../tests/consumer/rollout_test.go) saves the partial pair in each observation order, restores it into a fresh state, and checks duplicates and revocations.
