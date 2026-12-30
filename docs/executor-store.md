# Keep pending plans across commands

A bulk cancellation queues two provider calls. A later retry queues a third.
If the application saves only the newest plan, the first two calls can be
lost. [executorsql](../executorsql) stores one receipt, external action list,
optional payload and acknowledgment cursor per committed revision.

## Stage inside one transaction

Use `executorsql.Open(ctx, db)` with a SQLite or PostgreSQL `*sql.DB`.
Call `store.Create(ctx, workflow, machine.Initial().String())` once for a new,
already initialized instance. Handle any required startup effects separately.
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
