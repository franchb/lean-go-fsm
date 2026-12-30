# Keep pending plans across commands

A bulk cancellation queues two provider calls. A later retry queues a third.
If the application saves only the newest plan, the first two calls can be
lost. [executorsql](../executorsql) stores one receipt, external action list,
optional payload and acknowledgment cursor per committed revision.

## Stage inside one transaction

Use `executorsql.Open(ctx, db)` with a SQLite or PostgreSQL `*sql.DB`.
Call `store.Create(ctx, workflow, machine.Initial().String())` once for a new,
already initialized instance. For a chart with entry actions, use
[atomic creation](#create-or-restore-a-chart) instead.
For SQLite configure a busy timeout on each connection. The store uses
`UPDATE ... RETURNING` and requires SQLite 3.35 or newer or PostgreSQL.

```go
request := executorsql.Request{
    Workflow: q.Workflow, Operation: q.Operation, Event: q.Event.String(), Input: q.Input,
}
result, err := store.Execute(ctx, request, func(tx *sql.Tx, name string, revision uint64) (executorsql.Proposal, error) {
    state, err := machine.StateByName(name)
    if err != nil { return executorsql.Proposal{}, err }
    p, err := machine.StageCommand(ctx, q, machine.CommandEvidence{CanStage: true},
        state, revision, bindLocal(tx))
    return executorsql.Proposal{Receipt: (*executorsql.Receipt)(p.Receipt)}, err
})
```

The store locks the workflow before reading the command slot. Use the
supplied transaction for every local mutation. The callback runs only for a
new operation. Return the generated receipt, or nil for a disabled command.
An error or refusal rolls back all writes. A successful commit stores the
new state and revision with the receipt. Its final `ExternalCount` actions
are the ordered delivery plan. Include any additional data needed for
delivery in `Proposal.Payload`, for example a serialized named plan.

Use [ExecuteWithPolicy](checkpoint.md#record-a-final-rejection) to record
an explicitly authorized disabled command. The workflow lock serializes
the decision and rejection tables as one operation slot. The adapter
discards local writes on refusal before storing any rejection. For a
rejected operation, even plain `Execute` returns the saved `Rejection`.
Only decisions appear in the revision stream. Run schema initialization
and upgrade all writers together before enabling terminal rejections.

A matching retry returns the stored receipt with `Replay` true. A changed
event or input returns `ErrConflict`. After `ErrUnknown`, resubmit the same
command and ID to reconcile. Never infer rollback from a missing response.
Use `Lookup` by operation and `Revision` by revision for authoritative reads.
The application owns authorization, stable command identities, complete
input encoding and record integrity.

## Create or restore a chart

Call `CreateOrRestore` with a stable workflow ID and a transaction-bound
initializer. On a fresh insert the callback runs exactly once for that
attempt. A failed callback or transaction rolls back the state, local
writes and startup plan together. A successful insert reserves revision
zero for creation. The first ordinary command still has revision 1.

```go
instance, err := store.CreateOrRestore(ctx, workflow, func(tx *sql.Tx) (executorsql.Startup, error) {
    d, plan, err := machine.StageStart(ctx, workflow, executorsql.StartupOperation, nil, bindLocal(tx))
    if err != nil { return executorsql.Startup{}, err }
    return executorsql.Startup{State: d.State.String(), Plan: executorsql.Plan(plan)}, nil
})
```

On an existing instance the callback does not run. The returned state and
revision describe the current workflow, including any history. Use
`machine.StateByName(instance.State)` to decode it. Retry an uncertain
commit with the same workflow ID. If an earlier attempt committed,
`Created` will be false on the retry. Startup actions cannot be recreated
from a previously registered state-only instance.

Use `Head`, `Ack` and `DeliverNext` as for ordinary commands. The startup
plan is delivered first, with `StartupOperation` as its operation ID. This
ID is reserved even after all startup calls finish. Creation does not add
a synthetic command receipt to the monitor. Initialize all writers and
delivery workers with this version before creating new chart instances.

The [transfer test](../tests/chart-executor/startup_sql_test.go) races
creators and kills processes before commit, after commit and after provider
success. Lean checks single committed creation, silent restore and ordering
of startup and later command occurrences in the serialized model.

## Deliver one occurrence

```go
err := store.DeliverNext(ctx, workflow, func(p executorsql.Pending) error {
    _, err := machine.EffectPlan(p.Plan).DeliverNext(ctx, bindProvider)
    return err
})
```

The callback runs outside the database transaction. Return success only
after the provider accepts that occurrence. For a saved typed plan decode
`p.Payload`, check its identity and actions against `p.Plan`, and apply the
current `p.Plan.Next` before delivery. Do not use a stale cursor from the payload.
The store returns `sql.ErrNoRows` when drained. For asynchronous work, use
`Head` followed by `Ack(ctx, pending.Key())`. An out-of-order or duplicate
acknowledgment returns `ErrNotHead`. Reload after a lost acknowledgment.

The database orders acknowledgment. A competing worker or lost response
may repeat a provider call. Deduplicate by workflow, operation and ordinal
at the recipient. Use one active delivery worker per workflow when provider
attempts themselves must be serialized. Completed records stay available
for replay. Retention and compaction remain the application's responsibility.

## Coordinate delivery workers

Use `ClaimNext` instead of racing direct workers for the same workflow.
Drain all old direct workers before switching. The first successful claim
opts that workflow into claimed delivery permanently. Direct `Ack` and
`DeliverNext` subsequently return `ErrLeaseRequired` for pending work.
`Head` remains available for inspection.

```go
claim, err := store.ClaimNext(ctx, workflow, 30*time.Second)
if err != nil { return err }
_, err = machine.EffectPlan(claim.Plan).DeliverNext(ctx, bindProvider)
if err != nil { return err } // leave the occurrence pending
return store.AckClaim(ctx, claim)
```

Keep the claim intact. The claim generation changes on takeover. The
provider key from `claim.Key()` stays the same. A second claimant gets
`ErrLeased` before expiry. At expiry the old claim loses authority and
the head becomes eligible again. An expired or superseded acknowledgment
returns `ErrStaleClaim`. On an uncertain write inspect the current head and
wait for any live lease. The lease cannot withdraw an in-flight request.
Recipients still need to deduplicate by occurrence key.

Use a common nondecreasing clock across clients, including on restart.
`Open` uses wall time. `OpenWithClock` accepts a shared clock function
sampled under the workflow lock. Timestamps are signed, nonnegative Unix
nanoseconds. A clock that goes backwards violates the expiry assumption.
Reserve enough lease time for the external call and acknowledgment.

The [delivery contract](../executorsql/proof/DeliveryContract.lean) checks
exclusivity, takeover with a stable head, and removal of exactly one call
on valid acknowledgment. The Go worker uses the extracted availability
and claim checks. The [race test](../tests/executor/sql_lease_test.go)
holds an old claim while a second worker takes over on both databases.

## Delay, park and resume a failed head

Start with a retry policy on the first claim of each occurrence.

```go
policy := executorsql.RetryPolicy{
    MaxAttempts: 4, InitialDelay: 2*time.Second, MaxDelay: 5*time.Second,
}
claim, err := store.ClaimReady(ctx, workflows, 30*time.Second, policy)
if err != nil { return err }
if err := send(claim); err != nil {
    return store.Retry(ctx, claim, "provider unavailable")
}
return store.AckClaim(ctx, claim)
```

The first nonzero policy is durable for that key. `ClaimNextWithPolicy`
targets one workflow. `ClaimReady` tries the supplied workflow IDs in
order, skipping busy, empty, delayed or parked heads. Rotate the list for
fairness. Use only IDs intended for leased delivery.

With this policy the first three failures schedule retries after 2, 4 and
5 seconds. The fourth parks the occurrence. Attempts count granted leases.
If a worker disappears on the last attempt, the next claim after expiry
records the park before sending anything. `Retry` records a failed
attempt and releases its lease. `Park` requests an immediate operator hold.
Keep reasons short and omit sensitive data. A zero policy allows manual
parking and leaves automatic retry limits disabled.

Inspect `ListParked` and pass the selected item to `Requeue`. Requeue
resets the attempt budget without changing the head, its key or policy.
A previous park ID returns `ErrStalePark` after a competing requeue or
a new hold. Acknowledging the head clears that occurrence's policy.

Upgrade all delivery workers before enabling this feature. The model checks
admission at the saved deadline and cap, isolation of blocked workflows,
failure without advancement and exact requeue identity. The [Go test](../tests/executor/sql_retry_test.go)
checks the computed delays across restarts and races two operators.

## Check the behavior

The executor proof contract checks that the acknowledged prefix followed
by pending work equals all committed external calls in revision order.
An existing operation or an aborted attempt cannot append work. The model
assumes serialized writes. SQL locking, durable storage, serialization and
actual provider behavior are tested separately.

The [standalone consumer](../tests/executor/sql_test.go) stops a process
after commit and after provider success. Two reconcilers retry the original
request. Only the unacknowledged provider key repeats, then the first owner
and the second provider run. Run both databases with
`bash tests/postgres/with-cluster.sh bash tests/executor/verify.sh`.
The PostgreSQL cluster is private, temporary and socket-only.
