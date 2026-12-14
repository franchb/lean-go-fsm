# One Go handler for two SQL stores

Use `workflow.SQLite(ctx, path)` with a dedicated file or `workflow.Postgres(ctx, db)` with a dedicated PostgreSQL schema and a database/sql driver. Call `Close` on the returned store. SQLite requires cgo. PostgreSQL takes ownership of the supplied database on success.

1. Call `Create(ctx, run, initial, startup...)` once per fresh run. Supply non-nil opaque snapshot and effect bytes. Use valid UTF-8 without NUL for text fields.
2. Use `Admit(ctx, run, id, input)` to persist a FIFO slot. Reuse an ID only for identical input. Check `Committed` before interpreting `Accepted` or `Reason` in an admission or `Lookup` result.
3. A worker calls `ConsumeAny(ctx, step)`. The deterministic function receives the committed snapshot and input and returns a Decision. Persist a new snapshot on a refusal too. Leave external calls to effect handlers. A failed commit can repeat the callback. Read the latest version and bytes with `Load(ctx, run)`.
4. Call `ClaimNext(ctx, duration)`, deliver using the stable (run, version, index) key, then call `Ack(ctx, claim)` on the issuing store. An expired worker may lose the acknowledgement even after successful delivery. The recipient must deduplicate. A false claim means no available head right now.

A successful consume saves one receipt, advances one version and appends actions in order. SQLite serializes writers and can return ErrBusy after the busy timeout. PostgreSQL skips locked runs and reports ErrBusy if eligible commands remain but it cannot select one. A false consume without error means the worker saw no eligible work. Cross-run schedules may differ.

The [Lean contract](../examples/connection/proof/Portable.lean) relates the two commit models for any deterministic step, including rollback and lease validity. The [separate module](../tests/postgres/portable_test.go) tests real locks, rollback, restart, reason codes, lease expiry and stale acknowledgements. Run `bash tests/postgres/verify.sh` with PostgreSQL tools installed.

## Versioned command replies

Define a `workflow.Contract[C, R]` using concrete JSON types with deterministic round trips. Name the wire schema, validate every input and provide a pure handler. Store `api.Command(cmd)` as the exact input to Admit. Workers pass `api.Step` to ConsumeAny. On restart, call `api.Response(receipt)` on the receipt from Admit or Lookup. Both accepted and refused replies come from the first commit. A pending or legacy version-only receipt returns an error.

The [upload/v1 contract](../examples/upload/durable/replies.go) stores the pre-dispatch attempt, public reason and resulting state. A stale acknowledgement at attempt 8 still reports 8 after a successful resume to 9. Timer actions are intents for the application's worker. The [cross-driver test](../tests/postgres/replies_test.go) checks byte identity, conflict handling, rollback and effect counts.

Opening a store adds a reply text column with an empty default. Use keyed literals for Receipt, Decision, CommandDecision and Admission. Keep old schema decoders while their receipts or pending commands exist. Choose JSON representations that preserve identity, including unsigned integer widths. The Go codec rejects noncanonical encodings. Lean checks the typed upload result and the first-write ledger, assuming correct input identity and restoration of committed data.

## Isolate a failed command

Use `api.StepOrBlock` when a worker must keep serving other runs after it encounters an unreadable or invalid command. This opts into a durable block with reason `invalid-input` on decode or input validation failure. The original `api.Step` keeps those errors immediately retryable. A custom handler can return `workflow.Block("manual-review")` for a permanent failure. Use a stable, nonempty public reason code. Ordinary errors still roll back for retry. A business refusal still commits a decision and reply.

```go
receipt, committed, err := store.ConsumeAny(ctx, api.StepOrBlock)
switch {
case errors.Is(err, workflow.ErrBlocked):
    // A new block was saved. Continue polling other runs and delivering effects.
case err != nil:
    return err
case committed:
    log.Printf("committed %s/%s", receipt.Run, receipt.ID)
default:
    // No eligible command. Back off before polling again.
}
```

A block holds the entire command queue for one run, including commands admitted later. The snapshot, version, receipts and effect intents stay intact. Existing effects remain deliverable. `Lookup` still shows a pending command, and `Inspect` includes it in the backlog. Use `store.ListBlocked(ctx)` to see the run, command ID, sequence and reason without reading any payload.

After deploying a compatible handler, call `released, err := store.RetryBlocked(ctx, runID, commandID)`. Only a matching block is cleared. A missing or mismatched block returns `false, nil`. The next worker retries the original input in its original FIFO slot. Re-admitting the same command does not release it. If the problem persists, the command can block again.

Opening either store adds the `fsm_blocked_commands` table. Upgrade every worker before enabling blocking. Older workers ignore this table, so resolve outstanding blocks before rolling back. Custom implementations of `workflow.Store` need the two new methods.

The [Lean contract](../examples/connection/proof/Portable.lean) checks row preservation, blocked FIFO order, selection of a ready run after a blocked one and agreement with one ordinary commit after repair. It assumes serialized attempts and makes no fairness guarantee. The [separate Go module](../tests/postgres/blocked_test.go) tests both drivers, restart, retry, receipts and effects.

## Upgrade pending commands

Build one worker for the current schema and any number of earlier schemas. Supply pure input conversions and reply projections. For example, an old client sends an integer and reads a boolean while the current client uses named signals and structured replies.

```go
worker, err := workflow.VersionedStep(current,
    workflow.Migrate(old, upgradeOpcode, func(r response) (bool, error) {
        return r.Allowed, nil
    }))
if err != nil {
    return err
}
receipt, committed, err := store.ConsumeAny(ctx, worker)
```

Each route checks canonical input bytes and its original validator. Converted commands pass the current validator and use the current handler. The reply uses the original client schema. Read it with that client's `Response`. Keep retrying the same ID with the original bytes. Re-encoding the same operation under a new schema conflicts with that ID.

An unsupported schema, invalid input or failed conversion blocks the run. Use `RetryBlocked` after deploying the missing route. Handler and reply projection errors roll back for retry unless they explicitly request a block. Test your converters for compatibility before deployment.

[Lean checks the connection example](../examples/connection/proof/CommandMigration.lean) for each opcode and arbitrary queues. [The independent Go tests](../tests/postgres/versions_test.go) cover all 30 state and opcode pairs, mixed versions, restart, accepted and refused replies and reuse conflicts.

## Fair command scheduling

`ConsumeAny` uses one durable turn per nonempty run. New runs join the tail. New admissions to an already waiting run keep its place. A successful commit, including a refusal, sends any remaining work to the tail. A failed transaction keeps its turn. Blocked runs retain their place but are skipped until released. The selection rule applies to incoming commands. Effect delivery has its own lease order.

Opening either database installs `fsm_turns` and backfills existing pending runs in run ID order. Upgrade all writers together before resuming admission. Earlier versions do not maintain tickets. Reopen the upgraded store to backfill any missing tickets after all old writers stop.

With serial successful dispatches, a continuously available run with k eligible tickets ahead receives service within k+1 selections, assuming no older unavailable tickets rejoin ahead of it. [Lean checks this bound](../examples/connection/proof/FairScheduling.lean) for arbitrary tail arrivals. It gives no wall-clock bound or guarantee for repeating transaction failures, lock contention or concurrent PostgreSQL snapshots. [The portable test](../tests/postgres/fair_test.go) covers restart, new arrivals, refusals, isolation and retry.

## Durable one-shot timers

Return timer changes in `Decision.Timers` or a typed `Result.Timers`. They apply in order with the snapshot, receipt and effects. A name identifies one slot per run. A new arm replaces the old slot, using the commit version as its generation.

```go
// Inside a pure handler, use a deadline and command derived from durable input.
result.Timers = []workflow.TimerChange{
    {Name: "payment", Due: deadlineMillis, Input: timeoutWire},
    {Name: "reminder", Cancel: true},
}
```

Use one persistent clock across workers, for example Unix milliseconds. Supply a nonnegative absolute tick. Keep timer names stable and nonempty. Pass a complete encoded command as input. Use keyed literals for `Decision` and `Result`. Reserve the `@timer/` command ID prefix for the store.

```go
pending, fired, err := workflow.FireDue(ctx, store, time.Now().UnixMilli())
```

Poll alongside `ConsumeAny`. Each successful fire removes one due timer and admits its input in one transaction under `@timer/<generation>/<name>`. The pending receipt survives a restart. Poll `Lookup` for the committed result. `ListTimers(ctx, store, run)` returns active timers in due order. `Inspect` counts the command only after admission.

When a run has pending commands, a due poll reserves one durable FIFO position and returns false because the timer has no receipt yet. Keep polling and dispatching. Earlier commands can still cancel or replace the timer. The last earlier commit automatically admits a still-current timer at the reserved position. Later arrivals cannot pass it. A cancelled reservation can leave a sequence gap. A blocked run must resume before it can reach the reservation. An already admitted timeout remains an ordinary FIFO command.

[Lean checks the service bound](../examples/connection/proof/TimerFIFO.lean) for a reserved slot with a finite prefix under successful FIFO dispatches. [The SQL test](../tests/postgres/timer_fifo_test.go) races pollers and keeps the queue busy across restart. No background clock runs inside the store. Workers must agree on the clock. Upgrade every writer before reserving timers because earlier versions ignore reservations.

[The Lean slot contract](../examples/connection/proof/DurableTimer.lean) checks eligibility, cancellation, stale generations and single consumption. [The Go tests](../tests/postgres/timers_test.go) exercise both drivers with a controlled clock, restart, rollback and competing callers.

## Replay committed history

Both stores journal every committed command, including refusals, in the same transaction as its receipt. The log retains the input, sequence, command ID, complete decision, reply, ordered effects and timer changes even after a worker acknowledges an effect or consumes a timer. Failed transactions and pending commands create no entries.

```go
h, err := workflow.ReadHistory(ctx, store, run)
if err != nil {
    return err
}
snapshot, err := h.Replay(worker)
```

Use the same deterministic step and schema adapters as the original worker. Replay checks exact Go decision values, including nil versus empty slices, and compares the reconstructed bytes to the live snapshot captured by the read. A gap, repeated command ID, handler error or different result returns an error matching `workflow.ErrDiverged`. The log provides no tamper protection. Replay calls only your step. It has no store handle and does not send effects, arm timers or write receipts. Keep the step free of external side effects.

For a new run the checkpoint is the initial snapshot at version zero. Startup effects supplied to Create are outside command replay. Opening an earlier store captures its current snapshot as `Initial` at `BaseVersion`. History before that checkpoint is unavailable. Upgrade every writer together. Older writers can create gaps. The journal retains a full snapshot and application data for every commit, and ReadHistory loads the entire history for one run into memory. Plan storage and access accordingly.

[Lean checks reconstruction and decision agreement](../examples/connection/proof/WorkflowHistory.lean) for arbitrary deterministic input sequences. [The cross-driver tests](../tests/postgres/history_test.go) check recovery, divergence and queue isolation.

## Upgrade an active run

Deploy handlers that understand both snapshot formats first. [Review the candidate](../migration/README.md) against the old machine and representative histories. Then convert one run at a time with a uniquely named `UpgradePlan`.

```go
version, raw, err := store.Load(ctx, run)
if err != nil {
    return err
}
plan := workflow.UpgradePlan{
    Name: "connection/v2",
    Convert: convertControl,
    Check: checkEnvelope,
    CheckInput: checkCommand,
    CheckEffect: checkAction,
}
if err := workflow.UpgradeRun(ctx, store, run, version, raw, plan); err != nil {
    return err
}
```

The store locks the run and compares both version and exact bytes with the supplied checkpoint. A stale checkpoint or previously applied name returns `ErrStaleUpgrade`. Read again before deciding whether to retry. The converter must produce a changed, non-nil snapshot. The required check receives private copies of the original and candidate. Check business invariants and completed work there. Pending commands, blocked inputs and active timer payloads require `CheckInput`. Remaining effects, including leased effects, require `CheckEffect`. Missing or rejecting checks fail with `ErrIncompatible`. These functions must be pure and fast because they run inside the transaction.

An upgrade records the before and after bytes and replaces the snapshot atomically. It leaves the command version, stored receipts, pending work, timer identities and outstanding leases unchanged. Replaying a history containing upgrades requires the named plans, for example `history.Replay(step, plan)`. Replay checks each conversion at its recorded position, including consecutive upgrades at the same version. Keep historical decoders and plans available. If rollback is needed, deploy a compatible reverse plan with a new name.

[Lean checks a connection envelope change](../examples/connection/proof/LiveUpgrade.lean). The example preserves completed work and future decisions, including terminal connections. The [Go test](../tests/postgres/upgrade_test.go) races two upgraders with pending work on SQLite and PostgreSQL. Applications must establish compatibility for their own converters and the inputs they will accept after deployment.

## State-owned timers

Set `TimerChange.Owner` to a stable identifier for one visit to a state. Include that key in `Decision.TimerOwners` or `Result.TimerOwners` alongside every parent or parallel activation still active **after** dispatch. Derive keys from durable workflow data. A self-transition that exits and re-enters needs a fresh key.

```go
result.TimerOwners = []string{"session/1", "dial/2"}
result.Timers = []workflow.TimerChange{{
    Name: "connect", Owner: "dial/2", Due: deadline, Input: timeoutWire,
}}
```

Before processing new arms, the store removes timers and reservations owned by visits absent from the new list. An earlier exit therefore wins over a reserved timeout. Include surviving keys even on refusals. Return an explicit empty slice to exit all visits. A nil list while owned timers exist fails the transaction. Unowned timers keep their original behavior. Names remain unique per run, and an admitted timeout is already an ordinary command.

Use keyed literals for timer and decision structs. Upgrade all writers before using ownership. [The Lean contract](../examples/connection/proof/TimerOwnership.lean) assumes the application reports the actual active visits. [The Go test](../tests/postgres/owner_test.go) covers two reserved child timers, same-state re-entry, a parent timer and an unowned deadline.

## Bound automatic retries

Wrap a pure step before polling. The first attempt counts toward the positive limit. The first recorded failure fixes the budget for this run and command ID across restarts.

```go
worker, err := workflow.WithRetryLimit(api.StepOrBlock, 3)
if err != nil {
    return err
}
receipt, committed, err := store.ConsumeAny(ctx, worker)
```

On `ErrRetryScheduled` the failed head stays pending and its run rotates behind other eligible runs. Continue polling at your worker's retry cadence. The error wraps the original cause. At the limit the store returns `ErrBlocked` with reason `retry-exhausted` in `ListBlocked`. Inspect the failed count and limit with `workflow.RetryCount(ctx, store, run, commandID)`. A successful decision, including a refusal, clears the count. Only a matching `RetryBlocked` releases a blocked command and starts a fresh cycle.

Explicit blocks bypass the budget. Handler context cancellation, deadline expiration, database errors and crashes before commit do not count. Use the wrapper on every worker and keep external work outside dispatch. [Lean checks the recorded failure bound and row preservation](../examples/connection/proof/RetryLimit.lean). [The two-store test](../tests/postgres/retry_test.go) changes worker configuration across restart and verifies the original budget, isolation and repair.

## Fair effect delivery

`ClaimNext` rotates through eligible runs independently of command scheduling. One durable ticket represents a nonempty outbox, whether it has one effect or thousands. A successful claim sends that run to the tail. An expired lease can be reclaimed under the original (run, version, index) key. Later effects in that run wait for acknowledgement. Recipients must still deduplicate deliveries.

With k earlier eligible runs, the head of a continuously eligible run is claimed within k+1 successful serial turns, assuming new arrivals join the tail and no older unavailable run rejoins ahead of it. [Lean checks the model](../examples/connection/proof/EffectTurns.lean) for arbitrary acknowledgement outcomes. There is no delivery-time guarantee under contention, failed handlers, deferred attempts or parked leases. [The SQL tests](../tests/postgres/effect_fair_test.go) cover concurrent workers, stale acknowledgements and restart.

Opening an older store backfills tickets for pending effects. Upgrade all writers and delivery workers together. The PostgreSQL acknowledgement transaction serializes ticket removal with enqueue on the same run.

## Compact verified history

Call `workflow.CompactHistory(ctx, store, run, through, step, plans...)` to replace the journal prefix through a committed version with a checkpoint. The cut must be after `BaseVersion` and no later than `Version`. Export the original history first if you need to audit it. Removing journal entries is irreversible.

Compaction reads and replays the entire retained history, including the suffix. It runs application code outside the writer transaction. An invalid decision or missing migration returns `ErrDiverged`. The writer rechecks the snapshot, version, previous checkpoint and upgrade count under lock. A concurrent change returns `ErrHistoryChanged`. Retry with a fresh read.

After compaction, `ReadHistory` starts from the new snapshot. Upgrades through the cut are included in `BaseOrdinal` and no longer need replay plans. Later upgrades still require their named plans. Receipt rows, command identities, outstanding effects, timers and upgrade audit records remain available. Only the command journal is compacted. Choose a cadence that fits the cost of loading the retained history in memory.

[Lean checks prefix replacement and suffix replay](../examples/connection/proof/HistoryCompaction.lean). [The Go tests](../tests/postgres/compact_test.go) cover divergent histories, upgrade boundaries, old receipt retries and concurrent dispatch.

## Terminate and archive a completed run

Use `workflow.ArchiveRun(ctx, store, run, terminal)` to seal a finished run in place. The application supplies a pure `func([]byte) bool` that recognizes terminal snapshots. It runs under the writer lock, so keep it short. The caller must also account for any work kept outside the store.

The first successful call returns true. Repeating it returns false with no error. A nonterminal snapshot returns `ErrNotTerminal`. A pending or blocked command, an outstanding effect (including leased effects) or a live timer returns `ErrOutstanding`. Resolve that work before trying again. A concurrent admission either keeps the run from being archived or receives `ErrArchived` after the seal.

The seal is permanent. `IsArchived` reports status. New commands and live upgrades fail with `ErrArchived`, the run ID remains reserved and identical retries still retrieve their original receipts. Conflicting retries still return `ErrReuse`. Loading and replay remain available. Archival keeps data in the same database. Use [compaction](#compact-verified-history) separately for journal retention. Upgrade all writers before sealing any run because older versions ignore seals.

[Lean checks eligibility, terminal stability and reply preservation](../examples/connection/proof/RunArchive.lean) given an accurate terminal predicate. [The independent SQL tests](../tests/postgres/archive_test.go) cover outstanding work, restart and competing admission.

## Conditional commands from external clients

For an immediate command based on a particular read, give the client the revision from `LoadRevision`. Pass the same value back to `DispatchAt` with the original command ID and input bytes. Authorize access to the run separately.

```go
rev, snapshot, err := workflow.LoadRevision(ctx, store, run)
if err != nil {
    return err
}
// The client chooses its command from snapshot and supplies rev on submission.
input, err := api.Command(choose(snapshot))
if err != nil {
    return err
}
receipt, err := workflow.DispatchAt(ctx, store, run, id, input, rev, api.Step)
```

For a fresh ID, the store locks the run and checks its ID, version and SHA-256 snapshot digest before calling the handler. This catches a refusal that advances only the version and an upgrade that changes only the bytes. The command commits with its receipt, journal entry, timers and effects in the same transaction. The handler must be pure. A stale precondition returns `ErrStaleRevision` with no admission. Read again and reconsider the operation. A queued or blocked command takes precedence and returns `ErrBusy` for a new ID.

For an existing ID, identical input returns the original pending or committed receipt even after later changes or archival. Check `Committed`. Different input returns `ErrReuse`. A revision is a precondition, separate from command identity. A step error rolls back the immediate attempt. Use `Admit` and `ConsumeAny` for durable queued retry or isolation.

[Lean checks stale rejection, single-winner dispatch and receipt recovery](../examples/connection/proof/ConditionalCommand.lean) with exact snapshot equality. The [Go implementation tests](../tests/postgres/conditional_test.go) use a digest for the bytes and race two clients on both databases.
