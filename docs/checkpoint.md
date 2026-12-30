# Save a source checkpoint after partial confirmation

A reader starts at position 5 and submits A, B and C at 10, 20 and 30.
The sink confirms A and C while B times out. Saving 30 would skip B after
a restart. The [Go reader](../checkpoint/reader.go) offers these choices.

| What the reader observed | ReadyPrefix | WholeBatch | Saved |
| --- | --- | --- | --- |
| A and C confirmed, B timed out | 10 | No advance | 5 |
| B later confirmed on its original ticket | 30 | 30 | 5 |
| Save of 30 definitely failed | 30 | 30 | 5 |
| Retried save of 30 lost its reply | Blocked | Blocked | Unknown |
| Authoritative readback returned 30 | No advance | No advance | 30 |

The application chooses when to write. A proposal alone never moves the cursor.
Source positions are independent of executor delivery and monitor revisions.
If the sink uses generated command receipts, see [reconciliation](#confirm-a-source-command).

## Connect the reader

Use one serialized reader per stream generation. Start from the authoritative
saved cursor and the largest attempt number ever issued in this generation.
The [standalone consumer](../tests/consumer/checkpoint/reader_test.go) records
attempts separately from receipts and the cursor.

```go
r := checkpoint.New(7, 5, 0)
rows := []checkpoint.Occurrence{
    {Position: 10, ID: 'A'}, {Position: 20, ID: 'B'}, {Position: 30, ID: 'C'},
}
if err := r.Batch(rows); err != nil {
    return err
}
for _, row := range rows {
    ticket, fresh, err := r.Submit(row.Position)
    if err != nil {
        return err
    }
    if fresh {
        // Persist the attempt number before the sink can see the ticket.
        if err := recordAndSend(ticket); err != nil {
            return err
        }
    }
}
```

- Supply a **complete ordered prefix** after the cursor. Positions are strictly
  increasing unsigned 64-bit values. They can be sparse. Sort an unordered
  poll only if the source guarantees completeness. A reader cannot detect
  records the source omitted. A position must exceed the initial cursor.
- Identify each occurrence by generation, position and stable ID. Equal
  payloads can occur twice. A replacement at the same position needs a new
  ID. Bind receipts to the entire ticket, including the attempt. Never
  reuse attempt numbers after a restart. The reader refuses to wrap them.
- Pass each actual reply to `r.Receive(ticket, result)`. Use `Confirmed` only
  for durable acceptance. `TimedOut` keeps the attempt pending. Wait again
  on that ticket. `Failed` retires it and permits a fresh submission.
  Calling `Submit` on a pending or confirmed record returns its existing
  ticket and `fresh == false`. The application owns retry timing.
- To retry a shorter batch, call `Batch` again. Saving [A] keeps B's
  matching receipt for [B, C]. Replacing [A, B, C] with [A, X, C] drops
  both B and C's tickets. A late reply for either cannot confirm a new
  attempt. A matching tail can still receive replies while hidden.

## Confirm a source command

For each source partition choose a stable stream name. Use
`ticket.Operation(stream)` for the generated executor's operation ID.
The ID includes stream, source generation, position and occurrence ID.
The attempt changes on resubmission and stays out of the operation ID.
Reserve the `source1/` namespace in each destination workflow.

```go
cmd := checkpoint.Command{
    Stream: "billing/0", Workflow: accountID,
    Event: machine.EventBulk().String(), Input: input,
}
op, err := ticket.Operation(cmd.Stream)
if err != nil { return err }
req := machine.CommandRequest{
    Workflow: cmd.Workflow, Operation: op, Event: machine.EventBulk(), Input: cmd.Input,
}
// Submit req through the application's transaction runner.
// After a confirmed write or on recovery, read the committed record.
if err := reader.ConfirmCommand(ticket, cmd, lookup); err != nil {
    return err
}
```

Use the same event and canonical input on every retry. Supply an
authoritative `lookup(workflow, operation)` returning a
`checkpoint.CommandRecord`. Never feed a tentative proposal to the reader.
An uncommitted command, changed input, lookup error or stale ticket cannot
fill the gap. Only confirm source records through this path when relying
on the command evidence guarantee. The source must preserve workflow and
input for each occurrence. A replacement requires a fresh occurrence ID.
A disabled command without a durable decision stays unresolved by default.
An explicit final rejection is available through the separate outcome API.

After restart, submit the remaining source rows to the reader to obtain
**new tickets**. Look up the original command by its stable operation ID.
A committed record can confirm the new ticket. An old callback cannot.
A saved source cursor acknowledges durable processing, even when provider
calls are still pending. See the [SQLite worker test](../tests/executor/source_test.go).

## Record a final rejection

A disabled command can become valid later. Use the normal retry path unless
the application explicitly authorizes a permanent refusal for this input.
A handled business reply such as `SoldOut` is a regular committed decision.

The [SQL adapter](executor-store.md) accepts a policy for disabled commands.

```go
policy := func(q executorsql.Request, state string, revision uint64) string {
    if q.Event == machine.EventRetry().String() && state == machine.StateActive().String() && revision == 0 {
        return "never-started"
    }
    return "" // leave this operation open for retry
}
result, err := store.ExecuteWithPolicy(ctx, request, stage, policy)
if err != nil { return err }
if result.Receipt == nil && result.Rejection == nil { return retryLater }
return reader.ConfirmOutcome(ticket, command, store.Outcomes(ctx, policy))
```

Return an empty proposal only when generated dispatch is disabled. Always
return an error for a failed or uncertain evaluation. A policy-approved
rejection occupies the operation ID without changing the FSM revision or
staging effects. Later retries return that same outcome, even after another
command enables the event. A changed request conflicts. The original
`ConfirmCommand` still requires a normal receipt.

Reconcile a lost write response with an authoritative read. A verified
outcome may be a decision or a final rejection, never both. The SQL lookup
checks the stored reason against the policy using the original workflow
state, revision and input. Missing evidence, a changed reason or a timeout
cannot fill the gap. Custom lookups must enforce the same checks. Keep
the policy deterministic across deployments, or retain its old version.

The [recovery test](../tests/executor/rejection_test.go) saves 10 while
20 is disabled, stops a process after the rejection write, and advances
through 30 only after a new reader verifies all remaining outcomes.

## Resolve storage outcomes

`r.Proposal(checkpoint.ReadyPrefix)` returns the furthest position and an
advance flag. Use `checkpoint.WholeBatch` to require every active occurrence.
`r.Saved()` returns the confirmed cursor and whether it is known.

`r.Save(policy, write)` recomputes the proposal and calls `write(position)`
once, synchronously. Write exactly that position for this generation.
Serialize the write with the reader and exclude competing writers.

| Store outcome | Report | Reader behavior |
| --- | --- | --- |
| No eligible advance | No callback | Returns `ErrNoAdvance`. |
| Durable success | `SaveConfirmed` | Consumes only the saved prefix. |
| Definitely unchanged | `SaveFailed` | Returns `ErrSaveFailed` and preserves receipts. |
| Unknown, including a lost reply | `SaveUnknown` | Returns `ErrUnknown` and suspends work. |

During uncertainty, `Saved` and `Proposal` both return `(0, false)`.
Wait for the write to settle. Read the authoritative cursor and call
`r.ReadBack(generation, position)`. Only the prior or proposed position
can resolve it. Buffer incoming replies and present them again once
resolved. The reader ignores them while blocked.

After process exit, settle outstanding writes, reopen the store and use
`New` with its cursor and attempt counter. Volatile receipts are lost.
Retain enough source data to replay everything after that cursor. Duplicate
delivery is possible. The application owns synchronization, receipt
authenticity, storage durability, retention and provider deduplication.

## Transfer ownership in SQL

Use [checkpoint/sqlstore](../checkpoint/sqlstore/session.go) for a worker
that can fail over between processes. Use a `*sql.DB` connected to the
authoritative SQLite or PostgreSQL store. Each operation must commit on
its own. Run `sqlstore.Init(ctx, db)` once before starting readers.

```go
session, err := sqlstore.Claim(ctx, db, "billing/0", generation, initial)
if err != nil { return err }
saved, _ := session.Saved()
// Read a complete ordered batch after saved.
if err := session.Batch(rows); err != nil { return err }
for _, row := range rows {
    ticket, fresh, err := session.Submit(ctx, row.Position)
    if err != nil { return err }
    if fresh {
        // The attempt has already been reserved durably.
        if err := send(ticket); err != nil { return err }
    }
}
// Serialize Receive or ConfirmCommand calls, then save when ready.
return session.Save(ctx, checkpoint.ReadyPrefix)
```

Each claim explicitly takes over one stream generation, increments its
ownership number and returns the authoritative cursor and attempt counter.
Only a new generation uses the supplied initial position. A scheduler can
call `Claim` on worker restart. The adapter does not elect leaders or
cancel in-flight calls. Avoid competing claim loops.

A reservation or save checks the last read cursor, attempt and ownership
number in the same statement. If another worker took over, the old update
fails with `sqlstore.ErrFenced` even if the cursor has not moved. Stop that
worker. After `checkpoint.ErrUnknown`, discard the session. The replacement
must claim the row again. The new claim observes any prior completed write
and fences a delayed one. Uncertain reservations can leave unused attempt
numbers. Never reset counters or delete a row while its generation can recur.
The adapter requires SQLite with UPSERT and RETURNING or PostgreSQL.

See the [two-connection test](../tests/postgres/source_ownership_test.go).
It covers takeover with an unchanged cursor, a lost reservation reply,
a lost save reply and full-width unsigned positions.

## What the checks establish

The [proof contract](../checkpoint/proof-contract.json) pairs independent
[expected propositions](../checkpoint/proof/CheckpointContract.lean) with
[theorems](../checkpoint/proof/CheckpointProofs.lean). In the
[Lean model](../checkpoint/proof/CheckpointModel.lean), every proposed
advance after an arbitrary finite history covers a contiguous prefix with
matching submissions and confirmations. The saved cursor is monotone.
Only a confirmed write or an authoritative read of an unresolved proposal
can advance it. The contract also covers stale replies, split retries and
suffix invalidation. These properties assume the application supplies the
records and evidence described above.

For the receipt bridge, the contract checks logical operation identity,
preservation of the first serialized decision under retries and matching
committed records for each member of a saved prefix, including readback.
The model uses structured keys. The Go string encoding, lookup and actual
transaction boundaries are tested separately.

The final-outcome model checks refusal authorization, unchanged state and
revision on a terminal refusal, mutually exclusive operation slots, replay
and matching evidence across a saved prefix. It assumes truthful dispatch
and atomic writes. It treats the policy and authoritative ledger as inputs.

The SQL model assumes atomic, serially ordered row statements. Its
contracts check monotone counters and positions, rejection of old owners
across later statements, uniqueness of successful reservations and the two
possible orderings of an uncertain write and takeover. The SQL statements
and driver durability are outside the Lean proof.

The [extracted functions](../checkpoint/source/SourceCheckpoint.lean) scan
the prefix and apply the policy. CI replays translation validation and
[proof evidence](../checkpoint/proof-evidence.json). The Go reader,
handlers and storage are tested. An [oracle](../tests/checkpoint/Oracle.lean)
compares 512 cases with three records, four possible receipt states per
record, two policies and four storage outcomes. It compares the reply,
readback and a late B receipt as well as the original proposal.

Use `fsmtest.CheckCheckpoint` to compare cumulative attempts, confirmations,
the proposal, attempted saves, the reader's known cursor and the actual
stored cursor after each step. Observe each at its source. The consumer
requires the first mismatch for a write past B, a receipt credited to X
and a lost reply treated as success. Its [process tests](../tests/consumer/checkpoint/recovery_test.go)
use [named recovery points](recovery.md) immediately before and after the
cursor write. They kill one worker between complete file writes, then check
replay from disk. They cover at most three records per poll and exclude
torn writes and power loss.

```sh
lake build
bash tests/checkpoint/verify.sh
go test -race -count=1 ./fsmtest/...
```

Before recommending a release, run `bash tests/checkpoint/release.sh "$tag"`
with the published version that includes the change. The script runs the
consumer in a fresh module with workspaces disabled, verifies the selected
version and rejects any module replacement.
