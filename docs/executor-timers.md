# Commit a chart and its deadlines together

A retry can leave the same leaf and data active while replacing the timeout.
An old callback must lose its authority even when both configurations have
the same name. The [timed adapter](../executorsql/timed.go) uses the durable
clock checkpoint to tell the two attempts apart.

## Create or reopen

Start with an [executor store](executor-store.md). Bind it to the exact
`Table.Write` document used to generate a chart with timers and an executor.
Use a new workflow ID for each instance. Upgrade all writers before enabling
timed workflows. Keep the database and the document in trusted storage.

```go
timed, err := store.Timed(document)
if err != nil { return err }
instance, err := timed.CreateOrRestore(ctx, workflow, now, func(tx *sql.Tx) (executorsql.Startup, error) {
    d, plan, err := machine.StageStart(ctx, workflow, executorsql.StartupOperation, nil, bindLocal(tx))
    if err != nil { return executorsql.Startup{}, err }
    return executorsql.Startup{State: d.State.String(), Plan: executorsql.Plan(plan)}, nil
})
```

On creation, the initial clocks, state and startup work commit at revision
zero. A restore checks the document, workflow, revision and state against
the checkpoint. It preserves absolute deadlines and skips the callback.
Use the same persistent tick source across workers and restarts.

## Handle commands and callbacks

Pass ordinary commands to `timed.Execute(ctx, request, now, stage)`. Use
the same transaction-bound `StageCommand` callback as for `Store.Execute`.
Use qualified constructor names for the state, event and actions. Keep
`executor/timeout/v1/` reserved for timeout operations. Direct
`Store.Execute` and `Store.ExecuteWithPolicy` reject timed workflows.

Poll `timed.Due(ctx, now, limit)` for the earliest due activations of this
model. Save the entire returned `Timeout` when handing it to another worker.
For a callback `d`, supply `d.Operation()` as the command ID and the
generated event whose `String()` equals `d.Event`. Use the canonical bytes
of that command as `input`. For named inputs, obtain these bytes with
`MachineRequest()`. Pass the same input and transaction callback to
`timed.Deliver(ctx, d, now, input, stage)`.

Discovery can race a cancellation or re-entry. Under the workflow lock,
delivery rechecks the event, owner, generation and due tick against the
latest checkpoint. An early or stale callback leaves the receipt empty
and runs no local handler. A successful decision commits local writes,
the next state and revision, checkpoint, deadline index, receipt and
ordered external plan together. Save typed payloads in `Proposal.Payload`.
An error before commit rolls the transaction back. After `ErrUnknown`,
retry with the same activation and command bytes. A matching committed
callback returns its receipt with `Replay` set and adds no work.

## Check the boundary

The generated guarded executor contract checks one serialized workflow
and clock. It models a rollback as preserving both journal and clock,
and checks live activation, single consumption and the appended receipt
and pending calls. The application supplies a trusted clock, stable
input encoding and transaction-bound handlers. SQL locks, storage and
provider delivery are tested separately. Deduplicate at the provider by
workflow, operation and external ordinal.

Run the [typed upload consumer](../tests/sql-timers/timers_test.go) on
SQLite and a private PostgreSQL cluster with
`bash tests/postgres/with-cluster.sh bash tests/sql-timers/verify.sh`.
