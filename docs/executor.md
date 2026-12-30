# Execute actions across an application-owned commit

A cancellation disables access, removes shares, records the cancellation and
then contacts a provider. If removing shares fails, the transaction must roll
back. If the provider fails, the local cancellation must survive.

## Declare the boundary

Add an executor to a [flat Go table](../tests/executor/cmd/main.go),
[hierarchical chart](../tests/chart-executor/cmd/main.go) or
[composed subchart](../tests/child-executor/cmd/main.go).
For a row emitting `save, save, notify`, this declaration calls `Save` twice
in the same transaction, commits, then calls `Notify` once.

```go
Executor: &gotable.Executor[string]{
    Phases: []gotable.ActionPhase[string]{
        {Action: "save", Phase: gotable.Transactional},
        {Action: "notify", Phase: gotable.AfterCommit},
    },
},
```

List every action exactly once, including unused actions. The row determines
the order and count of calls. Compilation rejects an unknown action or phase,
a duplicate or missing entry, and any transactional call after a provider
call. An upgrade may add an executor. Once enabled, it must retain each
existing action's phase.

Use `Table.Generate` or the usual `import-go` and `gen` commands. The generated
package keeps `Step`, `Enabled` and the fixture formats. Use
`gen --snapshot=none` when the application persists its own state IDs.

The basic executor supports flat event commands with argument-free action
constructors. The generated interfaces have one method per constructor,
such as `Save(context.Context) error`. Bind the transaction, request ID and
application arguments to the handler instance. For finite named fields use
the [tuple companion](typed-executor.md) with explicit capture sources.
Startup dispatch supports `gotable.Chart` and `gotable.GuardedChart`.
Payload-bearing native constructors are unsupported.
An empty alphabet uses an empty phase list.

## Run a child in its owner's transaction

Declare `Subchart.Executor` and leave `Subchart.Child.Executor` nil. Use the
child's action alphabet for every call site and the flat parent. Call
`Flatten` and generate the resulting table. Start in the parent with
`Initial()`. Entering a child is an ordinary event passed to `Execute`
or `Stage`. Save the entire state to retain the calling site and history.

Each event has one commit boundary. On a call, transition actions precede
owner and child entry. A handled child event, even a silent stay, takes
priority over the owner's fallback. A named exit completes the child
transition and unwinds its remaining path before the owner exits and the
site's continuation runs. Fallback cancellation unwinds the active path,
then exits the owner and runs that site's cancellation actions. Validation
rejects a local write after an external action anywhere in these sequences.

The generated contract compares both phases with the inlined edge, checks
child priority and relates completed calls to delegated dispatch. Local
failure or an unconfirmed commit leaves no external calls or staged work
in the model. The application must roll back all tentative writes on
local failure. Run `bash tests/child-executor/verify.sh` to check the
[handshake consumer](../tests/child-executor/session_test.go). It restores
two callers at the same leaf and tests both named exits, cancellation and
rollback during child and owner exit.

## Start from a Lean FSM

The [revocation example](../tests/lean-executor/model/source/Revocation.lean)
uses a hand-written `fsm` and [eight domain claims](../tests/lean-executor/model/proof-contract.json).
Keep these as the source of truth. Add a [phase file](../tests/lean-executor/phases.json)
using the exact spelling of each Lean action constructor.

```json
{
  "phases": [
    {"action": "Invalidate", "phase": "transactional"},
    {"action": "Unshare", "phase": "transactional"},
    {"action": "BeginRevocation", "phase": "transactional"},
    {"action": "RequestRevocation", "phase": "afterCommit"}
  ]
}
```

Run these commands from the repository root. Use a separate output
directory for the derived Lean project and another for its Go package.

```sh
work=$(mktemp -d)
example=tests/lean-executor
go build -o "$work/fsm" ./cmd/lean-go-fsm
"$work/fsm" add-executor "$example/model/source/Revocation.lean" \
    "$example/phases.json" -o "$work/augmented"
source_file="$work/augmented/source/Revocation.lean"
"$work/fsm" gen --snapshot=none "$source_file" -o "$work/machine"
"$work/fsm" fixtures --complete "$source_file" > "$work/singles.json"
"$work/fsm" fixtures --two-commands "$source_file" > "$work/pairs.json"
```

1. `add-executor` evaluates the elaborated Lean machine and derives the
   handler bindings and both ordered plans. It checks total phase coverage
   and rejects a transactional occurrence after an external occurrence.
   Each occurrence counts, so `Bulk` calls `Unshare` twice. This path accepts
   flat DSL machines with nullary actions, simple ASCII constructor names,
   and no startup work. It checks that the Lean module has no existing
   declarations named `EffectHandler`, `handlerFor`, `transactionalActions`,
   `externalActions` or `releaseActions` before adding those names.
2. The command copies the original source and proof modules, appends the
   executor definitions to the copy of the machine and writes two new proof
   modules. It extends the v1 contract with the executor roots and 20
   theorem/expected-proposition pairs. Keep the generated project separate
   and regenerate it whenever the machine or phases change.
3. `gen` extracts and validates the combined source and checks all claims.
   Review `proof-evidence.json` with the generated manifest and domain
   requirements. The machine remains `Revocation`. Its existing constructor
   names, membership and fixture symbols stay the same. Omit
   `--snapshot=none` to keep generated JSON snapshots.

The executor proofs cover the model's bindings, ordered dispatch, commit
gate, retries and recovery plans. They allow repeated occurrences. The
[domain requirement](../tests/lean-executor/model/proof/RevocationContract.lean)
that requests emit exactly one notification catches a duplicate that is
legal under the executor rules. Review the expected propositions whenever
the declaration changes.

Run `bash tests/lean-executor/verify.sh` for the [standalone Go consumer](../tests/lean-executor).
It compares actual calls with v2 and v3 fixtures, checks all 28 proof pairs
and their source and manifest hashes, and rejects missing handlers and
altered proof contracts. Go behavior is tested. Handlers, truthful commit
reports, persistence, recovery and provider deduplication belong to the
application.

## Keep membership on a flat machine

Keep the existing `<Module>.inState` root when adding the four executor
roots and their proofs to a flat contract. Regenerate the package as usual,
including `--snapshot=none` if the application owns persistence. Existing
`Node` and `InState` calls keep their answers. Omitting the membership
export is also supported. The [four-state consumer](../tests/flat-membership)
compares all 16 answers with Lean and checks both versions of the facade.

Neither `inState` nor `startResult` requests transactional startup. The
composed executor requires its own inlining and dispatch claims. For
other executors, a chart proof or startup root selects the full chart contract.
Keep `openResult`, `transactionalStartup`, `externalStartup`, membership,
initial state, start result and all seven chart proofs together. Partial
contracts fail generation. Before emitting a flat executor the generator
checks that the Lean module declares none of the three chart startup
operations, even if all chart claims were removed. There is no new JSON field. Only chart executors expose
`ExecuteStart`.

## Run an attempt

```go
out, err := machine.Execute(ctx, machine.EventCancel(), run, provider)
```

The [SQLite example](../tests/executor/service_test.go) supplies both
`run` and the handlers. The runner owns the transaction and any retry policy.

1. Begin a transaction and read the current state. Call the supplied function
   synchronously with that state and the transaction's `LocalHandlers`.
2. Roll back a handler error or an unhandled decision. Otherwise write
   `Decision.State` in the same transaction and commit, even for an empty
   plan or a plan containing only provider calls.
3. Retry only a known rollback. Start a fresh transaction, reload the state
   and call the function again. A refusal on this attempt discards all
   earlier delivery work. Never retain the function or call it concurrently.
4. Return the final commit status. Return `Committed, nil` only after a
   confirmed commit. Only then does `Execute` invoke `ExternalHandlers`,
   stopping at the first error. Return `Indeterminate` if the commit outcome
   is unknown.

| Observation | Meaning |
| --- | --- |
| `RolledBack`, no error, `Handled == false` | The final attempt refused the event. |
| `RolledBack`, error | The local operation failed. No provider ran. |
| `Indeterminate` | Reconcile durable state before retrying or delivering. |
| `Committed`, no error | The decision committed and every requested provider call returned success. |
| `Committed`, provider error | The decision still stands. The provider may have applied the failing call. |

The returned decision describes the last evaluation. Check `Commit` before
treating its state or business result as durable. A handled silent loop
commits and calls no handlers. A disabled event rolls back and also calls
no handlers. With [outcomes](business-outcomes.md), a handled business
refusal can commit its own result.

## Resume a committed plan

The `bulk` and `cancel` commands both reach `Cancelling`, but only `bulk`
also owes a notification to the owner. A new `retry` decision cannot recover
this distinction. For durable delivery use `Stage` inside the application's
transaction. Give each command a unique operation ID within its workflow.

```go
decision, plan, err := machine.Stage(ctx, workflow, operation, state, event, local)
```

Roll back on error or refusal. Otherwise persist the next state and the
complete `EffectPlan` in that same transaction. The plan uses exported fields
and can be stored with `json.Marshal` even when state snapshots are disabled.
A worker reads **committed records only**, in commit order within a workflow.

```go
if plan.Next < len(plan.Actions) {
    next, err := plan.DeliverNext(ctx, bindProvider)
    if err != nil { return err }
    return saveIfCurrent(ctx, plan, next)
}
```

The factory `bindProvider(machine.DeliveryKey) machine.ExternalHandlers`
passes the workflow, operation and zero-based external ordinal to the
provider. Keep the action list immutable. Save progress conditionally on
the old cursor and identity, then reload before another delivery. For an
asynchronous acknowledgment, `plan.Acknowledge(key)` accepts only the
current key. A lost acknowledgment can cause another attempt with that
same key. The provider must deduplicate it for a single applied effect.
The application owns record integrity, transaction isolation and worker
coordination. Regenerate pre-release executor contracts with `import-go`
to include the additional claims.

For several in-flight plans, the [SQL executor store](executor-store.md)
retains each revision and delivers in order on SQLite and PostgreSQL.

## Reconcile a lost commit response

`StageCommand` adds a receipt lookup to the same transaction. Use a unique
key on (workflow, operation) and serialize the lookup and insert. Supply a
stable byte encoding of every application argument in `CommandRequest.Input`.
The event is checked separately. Keep the same ID and input on retry.

```go
proposal, err := machine.StageCommand(ctx, request, evidence, state, revision+1, local)
```

* With a committed `CommandEvidence.Recorded`, a match returns a copy of
  the original receipt and no plan, even if the workflow has moved on.
  A different event or input returns `ErrCommandConflict`.
* Set `CanStage` only when the authoritative store grants exclusive permission
  to insert and no previous attempt can still commit. Persist a new receipt,
  plan, state and positive revision atomically. A disabled command has neither
  receipt nor plan. Roll back on refusal or error.
* Otherwise pass zero evidence. `ErrUnresolved` leaves handlers untouched.
  An absent row on a replica or a timeout cannot authorize a second write.

A receipt records the original event, source, target, business result and
ordered actions. The final `ExternalCount` entries reference the plan by
ordinal. Keep the receipt immutable as the delivery cursor advances. Never
publish the tentative reply on a lost commit response. Reconcile from the
authoritative log. The [SQLite example](../tests/executor/receipt_test.go)
uses a finished transaction and a fresh immediate write lock to establish
absence. It races two reconcilers after both commit and rollback.

## Monitor confirmed revisions

Use a declaration with safety and progress rules. Bind a
[monitor pair](../gotable/pair.go) to one immutable receipt log. Start
at revision zero. After a restart restore the pair with the checkpoint's
revision and bind the same workflow again.

```go
stream, err := pair.Commits(workflow)
if err != nil { return err }
return receipt.ReportCommit(status, stream)
```

Report the database outcome even if a provider call subsequently fails.
A rollback leaves the pair unchanged. An unknown status returns
`ErrUnresolved`. A committed receipt advances the pair exactly once,
checking its source, event, destination, ordered actions and business
reply. The adapter translates qualified constructor names back to the
declaration's labels. A missing revision returns `gotable.ErrRevisionGap`
without advancing. Load the missing receipts in order before retrying.

Save the pair's checkpoint together with its position. Binding the pair to
a workflow also records that identity in the checkpoint. A restored or
migrated pair rejects another workflow, even at the same revision.
Use this pair exclusively for committed decisions. Redelivery at or below
the saved position is ignored, assuming an authoritative immutable log with
one receipt per revision. Acknowledgments never consume monitor budget.
See the [restart test](../tests/executor/commit_test.go).

### Verify redeliveries against retained receipts

Bind `StrictCommits` to check every covered revision, including those from
before a restart. Supply an authoritative lookup keyed by workflow and
revision. The operation ID is one of the fields to check, so a changed ID
must still retrieve the original decision.

```go
stream, err := pair.StrictCommits(workflow, lookup)
if err != nil { return err }
return receipt.ReportCommit(status, stream)
```

The [SQLite test](../tests/executor/strict_commit_test.go) reads a generated
receipt into `gotable.CommitRecord`. Preserve the qualified constructor names
and every occurrence in the action list. The monitor compares the workflow,
revision, operation, source, event, target, result and ordered actions sent
by `ReportCommit`. Command input bytes and the plan's external count stay
outside this observer interface.

An exact replay returns nil. A mismatch returns `gotable.ErrRevisionConflict`
and names the differing field. Return `nil, nil` from the lookup for expired
evidence. Missing receipts and lookup failures yield `gotable.ErrUnverifiable`.
Use `errors.Is` to detect either diagnostic or the underlying storage error.
All these outcomes leave the checkpoint unchanged. Retain the evidence
separately and bind the lookup again after restoring the pair.

The Lean contract checks that covered deliveries preserve the modeled
monitor memory and position, and that fresh contiguous receipts produce the
same result as ordinary replay. The application supplies truthful commit
reports, serializes observations and maintains the authoritative history.

### Catch up a strict stream in bounded pages

If revision 3 arrives first, `ReportCommit` returns `gotable.ErrRevisionGap`.
Keep that receipt. For [executorsql](executor-store.md), supply
`store.CommitLookup(ctx)` to `StrictCommits` and rebind a live context
after opening a new database connection. Ask the strict stream to read through revision 2, then
report revision 3 again. The target is inclusive and the positive limit
counts lookups per call.

```go
position, err := stream.CatchUp(2, 1)
if err != nil { return err }
raw, err := stream.Checkpoint()
if err != nil { return err }
// Persist raw and position together. Rebind the lookup after restart.
stream, err = gotable.RestoreCommitStream(doc, workflow, raw, position, lookup)
if err != nil { return err }
```

Repeat until `position` reaches the target. Each page checks the lookup key,
the next revision and the full observed decision. Missing evidence or a
storage error returns `gotable.ErrUnverifiable`. A mismatched identity or
decision stops the page before that revision. On error the returned
position and checkpoint still include every earlier verified receipt.
A target already covered requires no reads. Serialize catch-up with live
observations and retain the authoritative log for redelivery checks.

`RestoreCommitStream` requires a bound checkpoint and a fresh lookup.
Existing unbound version 1 snapshots remain readable by
`RestoreMonitorPair`. They carry no workflow evidence, so independently
verify their origin before binding. Use trusted storage to prevent
replacement or rollback.

The Lean contract compares pages of arbitrary lengths with uninterrupted
replay for any deterministic monitor update. It checks the first invalid
or missing record and the workflow and position required for restore.
The [SQLite consumer](../tests/executor/catchup_test.go) reads the executor
journal by revision and reopens the database after each page.

## Upgrade while deliveries are pending

Use `gotable.UpgradeWithPlans(previous, candidate, before, after)` during a
deployment. It runs the declaration and phase checks, then compares two
ordered slices of `gotable.DecodedPlan`. Keep the previous decoder available
until all records have been checked.

1. Freeze delivery or take a consistent snapshot. Decode each old record
   with the old version and its proposed replacement with the new version.
   Include the full list, even when its cursor is at the end.
2. Convert the generated plan with `gotable.EffectPlan(plan)`. Supply one
   canonical argument byte string per occurrence, including any recipient
   or other context bound by the application. Use a nil entry for a call
   with no data. Both decoders must agree on the meaning of those bytes.
3. Check the entire batch in the same order. Reject duplicate operation
   keys, changed calls or arguments, cursor movement and incompatible
   declarations. Install the checked result only if the live snapshot
   still matches. Resume at the saved cursor.

This conservative check allows changes to storage encoding. It assumes
the caller supplies complete batches and faithful decoders. It cannot infer
the meaning of application data. The [upgrade test](../tests/executor/plans_test.go)
loads the original plan into a second generated package and delivers only
the pending owner notification.

## Start and restore a chart

Set `Chart.Executor` and use `Chart.Generate`. Flattening checks the initial
entry path and every reachable list of exits, transition actions and entries.
An external action followed by a local action is invalid even when different
nodes declare them. The error includes the event sequence reaching the
conflict, the complete action list and the offending occurrence.

```go
out, err := machine.ExecuteStart(ctx, open, provider)
```

The generated `StartupRunner` reads the instance inside each transaction.
Pass `nil` to its callback only when the instance is absent. For a new
instance, persist the initial state with the local entry actions. Confirm
the commit before the executor runs external entries. Enforce uniqueness
or equivalent isolation when concurrent creators can race.

For an existing instance, pass a pointer to its saved `State`. The callback
returns that state, `Handled == false` and no actions. Return
`RolledBack, nil` without writing. This also applies when a retry observes
another creator's commit. A read or decoding error must abort the attempt.

For durable creation call `StageStart(ctx, workflow, operation, saved, local)`
inside the creation transaction. Persist its plan with the initial state.
A restored instance returns no new work. Load pending notifications from
their committed plans, even when creation itself needs no retry.

Use `Execute` for subsequent events, including a transition targeting history.
Restore preserves the entire configuration without entering any nodes.
An explicit resume event enters the remembered path and runs its entries.
Run `bash tests/chart-executor/verify.sh` for the
[standalone transfer consumer](../tests/chart-executor/chart_test.go).

## Replay creation and restore

Export a v5 suite from a chart executor with one tested event or an ordered
pair after each setup path. Both include refused events.

```sh
lean-go-fsm fixtures --lifecycle model/source/GoTransfer.lean > lifecycle.json
lean-go-fsm fixtures --lifecycle --two-commands model/source/GoTransfer.lean > lifecycle-pairs.json
```

Pass the checked export, expected machine, initial state and all declared
events to `fsmtest.ParseLifecycle`. The `startup` array gives the ordered
entry actions, including repeats. The `restore` field must be `everyBoundary`.
Use `TestedCommands()` to require singles or pairs. A v5 suite checks calls,
transaction outcomes and stored state. Use v4 for symbolic business replies.

Give `fsmtest.ReplayLifecycle` an independent action binding and a factory
returning a `fsmtest.LifecycleAdapter` with an empty store for each case.

1. `Open("create")` creates the instance. Bind startup actions with ID
   `create` and an empty event. Expect a commit even with no entry actions.
2. `Open("restore-0")` reloads the saved instance. It must report no
   creation, one rollback, no method calls and no durable writes.
3. `Send` runs each setup and tested event, with IDs starting at `1`.
   After each event, even a refusal or the last event, `Open("restore-N")`
   reloads the configuration saved after N events.

Return one chronological attempt and the new durable local writes per
operation. `State` reads the complete configuration from storage after each
open and dispatch. The [transfer test](../tests/chart-executor/lifecycle_test.go)
omits the second local entry, sends before commit and repeats the first
entry on restore. Each failure reports the operation, phase and occurrence.

The `preserveLifecycle` claim compares modeled runs with arbitrary restores
against the same runs with restores removed. It covers the final state,
event observations, ordered actions and pending keyed occurrences across
dispatches and acknowledgments. The Go replay checks actual handlers and
storage at the fixture boundaries. Test crash recovery and outstanding
delivery separately, as in the [startup plan test](../tests/chart-executor/chart_test.go).

## Execute a guarded chart

Set `GuardedChart.Executor`, call `Flatten`, then use `Table.Generate`.
Each declared input tuple becomes a finite event. With `Executor`, handlers
use the same argument-free signatures as on a plain chart. For a typed
companion, declare [guard bindings](typed-executor.md#capture-guarded-chart-fields)
and call `WriteNamed`. Store the complete
generated `State` with local writes. It includes the leaf, history and
saved fields. Each transaction attempt selects the two phases again
using its own read of that state.

In the [upload consumer](../tests/guard-executor/cmd/main.go), starting
part 1, attempt 2 runs `Record` locally and enters the sending leaf. Its
`Start` handler runs only after a confirmed commit. From that configuration,
`EventAckV1V2()` runs the local `Commit` handler. A stale `EventAckV1V1()`
matches an explicit refusal, so the parent cannot handle it. For
`EventAckV2V2()` both child guards miss and the parent requests `Review`
after commit. A refusal and an unmatched event both return `Handled == false`
and call no handlers. Use `WriteGuardTrace` and the companion's `Explain`
to distinguish them on the state read by that attempt.

The guarded `splitLifecycle` claim compares the next configuration, acceptance
and concatenated phases with the leaf-first Lean interpreter. It checks
modeled call order on success, silence on refusal and suppression of external
calls on rollback. Run `bash tests/guard-executor/verify.sh` to test the
generated Go handlers, retries and deep-history resume in a separate module.

## Observe actual calls

Run `bash tests/executor/verify.sh` from the repository root. The standalone
consumer generates the package and checks a missing method fails to compile.

* [ReplayExecutions](../tests/executor/executor_test.go) uses complete v2
  fixtures or ordered v3 pairs. Supply a fresh adapter per case, including
  its setup steps. Bind each fixture action independently to the expected
  phase, method name and argument strings. Record actual calls inside the
  operations that do the work. Logging the plan would miss a miswired method.
* [ReplayOutcomeExecutions](../tests/outcomes/executor_test.go) adds the
  v4 business result to the same replay, including every setup step. Use
  `fsmtest.ParseOutcomes` and return the symbolic reply alongside the
  execution log. A handled `SoldOut` commits, a disabled input has an
  empty reply and rolls back, and a transport error stops replay. The
  first mismatch identifies the command and either the reply or the call
  phase and occurrence. This replay expects no startup actions.
* `fsmtest.CheckExecution` compares one chronological log per attempt.
  Include the failing call, the transaction outcome and any provider
  attempts. Query committed local actions separately. For example, a failed
  write followed by success has two attempted prefixes and one durable
  sequence. Diagnostics identify the command, attempt, phase and occurrence.
* [CheckRecovery](../tests/executor/recovery_test.go) stops a child process
  at each commit or delivery boundary, reopens SQLite and compares the
  caller's outcome, local history, provider attempts and deduplicated count.

## What the evidence covers

The generated Lean contract checks the extracted `handlerFor` mapping,
the ordered split of `stepResult` into `transactionalActions` and
`externalActions`, and the `releaseActions` commit gate. For arbitrary
per-occurrence handler outcomes, the abstract executor dispatches the full
sequence on success and stops at the first failing call, including that
call. Refusals dispatch nothing. External dispatch requires a successful
local phase and a confirmed commit. A sequence of rolled-back attempts
contributes no external calls to a later attempt.

The durable model numbers the winning external list in order, with distinct
keys even for repeated calls. Other attempts stage nothing visible. An
acknowledgment advances only the current key. After any list of
acknowledgments, pending work is a suffix of the original keyed list.
The [bulk recovery test](../tests/executor/durable_test.go) exercises process
exit after commit, after provider success and after saving the first cursor.

With outcomes, the proof checks the reply and both phases against a
single declaration row. Every reachable state has a handled setup path,
and the second command in each pair starts at the first command's target.
Serialization of the fixture file and actual Go calls are tested separately.

For each serialized operation slot the model checks receipt agreement
with the declared transition and external suffix. Once written, a decision
survives arbitrary retries. Replay and conflict produce no new plan, and
unresolved evidence authorizes no write.

For any deterministic update of monitor memory, the modeled position
and memory match folding over fresh, contiguous committed receipts.
A gap stops the fold. Provider success or failure leaves the observation
unchanged. The Go adapter additionally reports unresolved commits.

For compatible decoded plans the model preserves both the acknowledged
prefix and pending suffix with their keys, actions and arguments.
An accepted batch retains the original sequence and unique operation IDs.

For charts the contract compares the concatenated phases with the
interpreted lifecycle, including history. It checks fresh entry order,
the startup commit gate and preservation of a saved state with empty
plans on restore.

These claims assume truthful commit reports. The generated Go bindings,
handler behavior, database isolation, completeness of the observer and actual
provider delivery remain trusted or tested. The standalone suite checks
reordered and premature Lean dispatch, then separately tests Go mutations
that leave identical business snapshots.
