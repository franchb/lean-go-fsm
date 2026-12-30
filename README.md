# lean-go-fsm

Write a workflow or protocol in Lean, prove the rules it must obey, and call its generated transition function from Go. For example, an order service can prove that every refund follows a charge, then use the generated package to decide which action to execute when payment arrives.

```go
import order "github.com/franchb/lean-go-fsm/examples/order/machine"

state, actions := order.Step(order.Initial(), order.EventPay())
// state is Paid. The single returned action is Charge.
```

A Go service that imports a generated machine needs only Go and the standard library to run the transitions. The caller delivers events and executes the returned actions in order. Lean and the extractor run when building or checking a model.

## Features

For busy, long-running services, use [state-owned timers](workflow/README.md#state-owned-timers), [bounded retries](workflow/README.md#bound-automatic-retries) and [fair effect delivery](workflow/README.md#fair-effect-delivery). Clients can [submit conditional commands](workflow/README.md#conditional-commands-from-external-clients). Operators can [compact verified history](workflow/README.md#compact-verified-history) and [archive completed runs](workflow/README.md#terminate-and-archive-a-completed-run).

The [portable workflow API](workflow/README.md) supports SQLite and PostgreSQL. It can [migrate pending commands](workflow/README.md#upgrade-pending-commands), rotate busy queues, [persist timers](workflow/README.md#durable-one-shot-timers), [replay decisions](workflow/README.md#replay-committed-history) and [upgrade active runs](workflow/README.md#upgrade-an-active-run). See [checkout cancellation](examples/checkout/service/README.md#cancel-an-order) for in-flight work and reverse compensation.

| What your Go application needs | What the project provides |
| --- | --- |
| Define legal transitions and prove workflow rules | A total transition-table DSL with coverage checks, inductive reachability, ordered traces, and decision procedures for safety, precedence, and bounded reachability. [Flat machines](#declare-a-flat-machine) |
| Share behavior across related states | Single-active-leaf statecharts with inherited handlers, ordered exit and entry actions, explicit re-entry, internal transitions to descendants, and shallow or deep history per composite. Lean proves flattening preserves the trace. [Hierarchical machines](#hierarchical-machines) |
| Accept commands carrying real data | Typed input constructors, data-dependent guards and updates, and generated `StepInput` and `StepEffects` functions. The upload uses attempt IDs to ignore stale acknowledgements and timers. [Typed inputs](#typed-inputs-and-guards) |
| Wait for an external decision | Hold a transition in its source state with a persistable token, defer the destination effects until a matching approval commits it, and reject competing commands and stale decisions. [Held transitions](#hold-a-transition-until-an-external-decision) |
| Inspect which commands apply | `Enabled` checks a finite event, `EnabledEvents` lists handled kinds, `EnabledInput` checks a particular payload, and `InState` tests leaf or ancestor membership. [Go inspection API](#inspect-a-machine-from-go) |
| Combine independent observations | Route an event to one component or update both from one observation. Derive ordered actions when a predicate changes, such as a rollout gaining or losing readiness. [Composition](#independent-machines) · [Predicate changes](#emit-actions-on-predicate-changes) |
| Resolve competing region transitions | Give a parent exit priority over a local update. A single rollout review can abort monitoring and suppress promotion. [Rollout conflict example](examples/rollout/README.md#resolve-an-abort-and-promotion-in-one-observation) |
| Resume work after restart | Versioned JSON state snapshots and a Go runner with an optional save hook. The shared SQLite outbox commits effects with a workflow snapshot and retries delivery with stable IDs. Order uses it for payments and upload adds durable timers. A restarted worker can call `DeliverAny` to discover pending effects across instances and deliver them in per-instance order. Handlers can call `Renew(ctx)` on progress during a long-running delivery, return `RetryAfter` to persist a retry deadline, or return `Park` to wait for repair. Operators inspect and requeue parked effects while other instances progress. Versioned effect payloads let new workers drain old queues. Order, deployment and upload use `ApplyOnce` to recover a committed version after a lost response. [Persistence](#persist-a-state) |
| Inspect and verify a build | Native Go extraction, required translation validation, and proof evidence bound to the build. Export a JSON control table or render a Graphviz diagram. [Generation](#generate-and-verify) · [Model review](#review-a-model) |
| Test a Go handler against the model | Export finite transition cases or concrete typed requests. Lean checks replay and coverage, including typed guard outcomes and effect arguments. [Conformance fixtures](#test-a-go-handler-against-the-model) |
| Review a deployment | Diff control tables, check saved state IDs, apply reviewed renames, find a shortest distinguishing finite event sequence, and replay concrete payloads against both versions. [Upgrade checks](#review-changes-between-model-versions) |

The [examples](#examples) list their kernel-checked claims. The [public roadmap](ROADMAP.md) records the milestones and their Go use cases.

## Start from a typed Go table

Install the [CLI](#generate-and-verify) and add `github.com/franchb/lean-go-fsm/gotable` to your Go module. Use distinct string types for states, events and actions. This example lists a disabled event and an explicit silent loop.

```go
//go:generate go run ./cmd/generate

type State string
type Event string
type Action string

var Door = gotable.Table[State, Event, Action]{
    Name: "Door", States: []State{"open", "closed"}, Initial: "closed",
    Events: []Event{"push", "close", "wait", "locked"},
    Actions: []Action{"notify", "ready"}, Startup: []Action{"ready"},
    Rows: []gotable.Row[State, Event, Action]{
        {Source: "closed", Event: "push", Target: "open", Actions: []Action{"notify"}},
        {Source: "open", Event: "close", Target: "closed"},
        {Source: "closed", Event: "wait", Target: "closed"},
    },
}
```

In `cmd/generate/main.go`, import the declaration package and call `Door.Generate(context.Background(), "model", "machine")`, checking the returned error. Run `go generate .` from the declaration directory. The generator invokes `lean-go-fsm import-go - -o model` on the validated declaration, then `lean-go-fsm gen model/source/GoDoor.lean -o machine`. Keep the two output directories separate. A second run compares existing files. To review changes, generate into fresh directories.

Use `Door.Compile()` for the independent Go interpreter. Its `Start` and `Step` return copies of ordered actions. A missing row stays in place and reports false. Duplicate keys, undeclared labels and invalid startup actions fail validation. The generated Lean contract checks unique keys, startup, dispatch on every declared pair and agreement of every finite trace with the declared rows. This covers the normalized table. The Go declaration builder, serialization and generated Go runtime are tested separately.

See the [complete kiosk project](tests/gotable/kiosk.go), [generator](tests/gotable/cmd/generate/main.go) and [comparison test](tests/gotable/kiosk_test.go). Run `bash tests/gotable/verify.sh` to generate and test it outside this checkout.

Add [business outcomes](docs/business-outcomes.md) to distinguish a handled refusal such as `SoldOut` from a disabled command. `Decide` returns the reply alongside the state and ordered actions.

Use the [typed effect executor](docs/executor.md) to run local handlers in your transaction and contact providers after a confirmed commit. For a hand-written Lean FSM, [derive the executor from its actions](docs/executor.md#start-from-a-lean-fsm) with `add-executor` and a phase file. The [SQLite consumer](tests/executor) tests retries, miswired handlers and recovery after process exit.

For multiple pending revisions, use the [SQL executor store](docs/executor-store.md) with SQLite or PostgreSQL. The [recovery test](tests/executor/sql_test.go) kills a worker between provider success and acknowledgment. [Monitor catch-up](docs/executor.md#catch-up-a-strict-stream-in-bounded-pages) can read the same receipts in bounded pages.

For durable delivery, store the plan and receipt from [StageCommand](docs/executor.md#reconcile-a-lost-commit-response) in the application transaction. Report confirmed revisions to a monitor pair. The [reservation tests](tests/outcomes/executor_test.go) compare actual handler calls and business replies together. The [upload](docs/typed-executor.md) captures named fields at dispatch. The [transfer chart](tests/chart-executor) runs startup, exits and entries across the same commit boundary.

After a restart, [confirm source tickets from durable receipts](docs/checkpoint.md#confirm-a-source-command). For multiple workers, [claim the reader in SQL](docs/checkpoint.md#transfer-ownership-in-sql) to fence old writers. A [strict monitor](docs/executor.md#verify-redeliveries-against-retained-receipts) can compare each redelivery with the original decision. For typed commands, use [the generated request encoder](docs/typed-executor.md#reconcile-a-typed-command). The [guarded upload](tests/guard-executor) demonstrates rollback and parent fallback.

### Check business rules declared in Go
Use [control properties](docs/control-properties.md) to check closed sets, absorbing states and explicit refusals on reachable states.

Attach `Properties` to a [typed checkout table](tests/gotable/order.go). Run `go generate .` with the matching CLI.

```go
Properties: []gotable.Property{
    gotable.RequiresBefore(Dispatch, ConfirmPayment),
    gotable.NeverAfter(Dispatch, Cancel),
},
```

Only an accepted event in a strictly earlier dispatch counts. Startup has no prior events. A refused confirmation does not count. An explicitly handled silent loop does. A cancellation blocks the protected action on later inputs. Each rule spans one machine lifetime.

`Compile` validates the table structure. `Check` also explores each property from startup. `Generate` and `import-go` reject a violation. For each passing property the generated Lean contract checks an inductive invariant on the extracted model for every finite event trace. The application is responsible for the meaning of payment confirmation and delivery of emitted actions.

### Scope safety rules to a cycle

[Repeated orders](tests/rules/orders.go) use a fresh set of rules for every accepted boundary.

```go
gotable.PerCycle(NewOrder,
    gotable.RequiresBefore(Dispatch, ConfirmPayment),
    gotable.AtMostOnce(Dispatch),
    gotable.NeverAfter(Dispatch, Cancel),
)
```

Startup opens the first cycle. An accepted `NewOrder` resets the enclosed rules **before** the boundary's actions. A refused boundary leaves their memory intact. The boundary itself can count as a prerequisite only for future dispatches. Other rules keep their lifetime scope. Nested scopes are rejected. Coverage reports and proof indexes refer to individual rules in declaration order. Use keyed literals for `Property` and compare fields individually because a group contains a slice.

The generated proof checks the rules on the whole trace, including across repeated visits to the same state. JSON restoration recovers the flattened control and chart history. An application that independently monitors observed events also needs its rule memory.

### Spend a permission once

`gotable.Consumes(Dispatch, ConfirmPayment, Cancel)` gives each payment one shipment. A handled grant makes a single permission available **after** its actions. Another grant replaces an unspent permission. Revocation clears the permission **before** its actions. Each protected emission spends one, even within the same batch. Startup has no grant. Refused events have no effect. Wrap this rule in `PerCycle` to clear any unused permission at the boundary.

The generated safety theorem covers every finite input trace of the model. It assumes the application supplies the correct grant and revocation events and delivers actions as modeled.

### Start a rule on a business outcome

```go
gotable.RequiresResult(Ship, Retry, "Reserved")
gotable.ConsumesResult(Ship, Retry, "Reserved", Cancel)
gotable.AfterResult(Retry, "Reserved", gotable.Within(2, Done))
```

Each qualifier must name a declared event and one of its nonempty outcomes. A matching handled decision grants permission after its actions. Revocation still takes effect before its own actions. The response budget starts at the trigger's destination and includes every later handled step. A different result neither grants the permission nor restarts the budget. A disabled command costs zero steps.

[The fulfillment consumer](tests/outcomes/fulfillment_test.go) observes both `SoldOut` and `Reserved` on retry. It checks a refusal during an outstanding request and a later `SoldOut` that spends one step. Generated Lean safety, response, coverage and migration contracts use the decision's result when matching the trigger.

### Check typed payloads and updates

[The sensor example](tests/rules/sensor.go) keeps the highest reading since the last reset. It uses a named `uint8` type, three legal register values and four possible inputs.

```go
table, err := Sensor.Table()
if err != nil {
    return err
}
return table.Generate(ctx, "sensor-model", "sensor")
```

Declare a `gotable.DataChart[State, Event, Action, Level]`. List legal state/value pairs in `Configs` and legal event/payload pairs in `Inputs`. Each `Guarded` row compares the payload with the saved register. Use `Any`, `Equal`, `Different`, `Less`, `LessEqual`, `Greater` or `GreaterEqual`. Set `Refuse` for an explicit rejection. Accepted rows can keep the register, use `StorePayload` or assign a `SetValue` constant. The checker reports gaps, overlaps, unused guards and updates that leave the declared set.

Lean checks unique classification, dispatch with ordered actions and closure of the invariant. The Go example checks all 12 pairs against an independent maximum calculation. `Value.Label()` gives the flattened label, such as `sampleV2`. This API enumerates one unsigned register and one payload per event. Validate external values before mapping them to the generated constructors. Cost grows with the product of the two domain sizes.

### Compare multiple typed fields

Use `gotable.TupleChart[State, Event, Action, PartNumber]` for a fixed list of unsigned fields sharing one Go type. [The upload example](tests/rules/parts.go) checks the part and attempt together.

```go
PartRule{
    Source: "waiting", Event: "ack", Target: "waiting",
    When: []gotable.Compare{gotable.Equal, gotable.Equal},
    Actions: []Action{"commit"},
}
```

`Fields` names the positions. Declare the legal tuples in `Configs` and `Inputs`. Each guard compares every incoming field with its corresponding saved value. All comparisons must match. Use `Any` for a field that cannot affect selection. An empty `Set` keeps the tuple. Otherwise give each field a `Keep`, `StorePayload` or `SetValue` assignment. Updates are simultaneous and must land in a declared configuration. Explicit refusals preserve the entire tuple and emit nothing.

Call `Parts.Table()` and generate the returned table. The Lean contract checks unique selection, dispatch agreement and closure over the declared combinations. [The Go test](tests/rules/parts_test.go) exercises each pair, including correct parts with stale attempts.

### Generate named tuple inputs

Use `Parts.WriteNamed(w, "named", "example.org/policy/parts")` to write a Go file in a companion package. Supply the import path of the machine generated from the same declaration. [The generator](tests/rules/cmd/generate/main.go) creates both packages.

```go
next, actions, handled, err := named.Dispatch(state, named.Ack{Part: 1, Attempt: 2})
```

Pass value inputs. An undeclared tuple returns `ErrDomain` with the original state and no actions. A declared refusal returns false with a nil error. `Encode` and `Decode` translate events, and `Inspect` returns the original control name and a `Fields` value. Field types use the underlying unsigned width of the chart's numeric type. Use ASCII identifiers beginning with a letter for input kinds and field names. Generated names must be distinct after capitalization.

Lean checks the modeled named codec on the declared domain, including uniqueness and dispatch agreement. [Go tests](tests/rules/named_test.go) exercise generated conversions, every input and state, and out-of-domain handling.

### Match replies to single-use attempts

[The interleaved request example](tests/rules/attempts_test.go) uses two typed attempt IDs.

```go
type AttemptID string
requests := gotable.Requests[AttemptID]{Name: "Attempts", IDs: []AttemptID{"A", "B"}}
table, err := requests.Table()
```

Each ID starts fresh. `requestA` marks A pending and emits `sendA`. Only a pending A accepts `replyA` or `cancelA`. Either retires A, and only a reply emits `completeA`. Other IDs keep their status. Duplicate, premature and late replies are silent refusals. The generated Lean contract checks addressing, routing and stale replies. The Go example also tests JSON restoration with both requests pending.

Use a distinct attempt ID for each retry. The application maps external identifiers to declared attempts and must keep this mapping stable across restarts. The model supports one to six declared IDs, with three states per ID and three events per ID. The combined state count is 3ⁿ, so keep the set small. A new machine starts fresh and has no memory of earlier instances.

### Reuse request slots across retries

For a long-running workflow, use [childwork.Slots](childwork/slots.go) with stable names for the operations that can run at the same time.

```go
slots, err := childwork.NewSlots("order-9", "scan", "index")
if err != nil { return err }
ticket, err := slots.Request("scan")
if err != nil { return err }
snapshot, err := slots.Checkpoint()
```

Commit the checkpoint with application state before sending the ticket. Serialize calls per workflow. A worker returns the entire ticket, including its generation. Apply a result only when `slots.Reply(ticket)` succeeds. `slots.Cancel(ticket)` retires the same request. Deliver any external cancellation separately. Another `Request` reuses that slot with a new generation. Generations stop at the largest uint64.

Resume with `childwork.RestoreSlots("order-9", snapshot, "scan", "index")`. Keep the latest trusted checkpoint and never reuse a workflow identity after losing its history. Lean checks slot isolation and retirement after arbitrary future interleavings. [The Go test](tests/rules/slots_test.go) exercises cancellation, restart, late replies and 100 generations.

### Coordinate parallel regions

[The jobs example](tests/rules/jobs.go) declares a `gotable.Parallel[State, Event, Action]` with three regions. Call `Jobs.Table()` to validate the product, then use the usual `Generate` method. Each region supplies local states, an initial state, an absorbing final state and a list of `Proposal` values.

Every region sees the same event and pre-dispatch configuration. The first enabled proposal for a nonempty `Claim` wins that resource for this dispatch. Independent proposals run in region order. Losing and idle regions keep their state. The reserved `Complete` action runs last when all regions become final. That configuration refuses all further input. The example lets one worker and the audit region finish on the first tick and the remaining worker on the second.

The generated Lean contract checks dispatch against the regional resolver, the completion count and final-state absorption. The Go test also compares the shared-worker case with a conflict-free broadcast. The API models synchronous dispatch. The application owns goroutines and effects. Use at most 256 combined configurations.

### Generate reachable parallel configurations

Set `Parallel.ReachableLimit` to a positive number up to 256 to explore from the initial region tuple. The default zero keeps the complete product, which also permits restoring arbitrary combinations. With reachable generation, only discovered configurations have constructors. Use the complete product if older snapshots require other combinations.

[The barrier example](tests/rules/barrier.go) synchronizes nine binary regions in a single broadcast. Of 512 possible combinations only two can occur. Introducing a shared resource creates a third reachable configuration. If exploration exceeds the limit, generation fails without returning a partial table.

The generated Lean contract checks a path to each emitted state, dispatch against the independent region resolver and agreement on every finite continuation including refusals, action order and final completion. [Go tests](tests/rules/barrier_test.go) exercise the generated two-state machine, resource contention and a deliberately short limit.

### Monitor a running handler

Call `Orders.WriteMonitor(w, "audit")` during generation, where `w` writes a Go file in package `audit`. Use the same declaration for `Generate`. [The generator](tests/rules/cmd/generate/main.go) and [the external test](tests/rules/monitor_test.go) show live monitoring, replay, recovery and deliberate violations.

```go
m, err := audit.NewMonitor("awaiting", nil)
if err != nil {
    return err
}
if err := m.Observe(gotable.Observation{
    Event: "confirmPayment", Handled: true, State: "ready",
}); err != nil {
    return err
}
checkpoint, err := m.Checkpoint()
```

Supply the handler's actual startup and each observed result in order, including refused commands. Use the declaration's original labels. `Observe` checks the handled bit, target, ordered action list and safety properties. A failed observation leaves the last good checkpoint intact. `Replay` stops at the first failure. Use `errors.Is` with `gotable.ErrProperty`, `gotable.ErrDiverged` or `gotable.ErrCheckpoint`.

Persist the checkpoint with the application's state and stream position. Resume with `audit.ResumeMonitor(checkpoint)` and feed only the remaining observations. Use one serialized stream per monitor and trusted storage. A checksum detects accidental damage. The declaration digest and per-rule reachability checks reject incompatible snapshots. They cannot authenticate data or detect rollback.

The generated Lean claims cover each rule's verdict on a sequence of observations and continuation from the saved control and flag. Go tests cover the wrapper, encoding and recovery. Safety constructors require a safety rule. Progress rules also have dedicated runtime observers. A monitor cannot detect an unreported event or ensure delivery of an external effect.

### Check the business reply at runtime

For a table with `Outcomes`, use `ObserveDecision` on the safety, progress or paired monitor. The new method takes a `gotable.ObservedDecision` containing the usual `Observation` and the actual `Result`. An empty result denotes a disabled command. A handled command needs its declared nonempty result, including an explicit `NoReply`. A transport failure is a separate error. Resolve it before submitting an observation.

```go
err := monitor.ObserveDecision(gotable.ObservedDecision{
    Observation: gotable.Observation{Event: "retry", Handled: true, State: "declined"},
    Result: "SoldOut",
})
```

A wrong or missing reply returns `ErrDiverged` without advancing the checkpoint. Use `gotable.ReplayDecisions` for a stream. `WriteMonitorFixtures` selects v2 for declarations with outcomes. Compare the actual handler with `MonitorSuite.CheckDecisions`. Tables without outcomes keep the v1 format and the original `Observe` and `Check` methods. [The reservation consumer](tests/outcomes/monitor_test.go) changes only a retry reply after restart. The generated Lean contract checks decision agreement, preservation of the modeled checkpoint on a wrong result, and fixture coverage when enabled.

### Resume a monitor after a compatible upgrade

Keep the original `Write` document with the checkpoint. Call `gotable.Upgrade` or `GenerateUpgrade` and serialize the returned effective table. [The migration test](tests/rules/migration_test.go) adds a decline command to an order service and checks every restart boundary.

```go
m, err := gotable.MigrateMonitor(oldDocument, effectiveDocument, checkpoint)
if err != nil {
    return err
}
nextCheckpoint, err := m.Checkpoint()
```

The generated audit package also exposes `MigrateMonitor(oldDocument, checkpoint)`. Migration validates the old binding, checks the upgrade again and matches each safety flag by the entire rule, including its scope and revocation. It accepts reordering. By default, changes to the safety rule set or progress declarations require replay and return `ErrReplayRequired` when the upgrade is otherwise compatible. Preserve strict coverage when it was enabled.

Store the new checkpoint atomically with the upgraded application state. Ordinary restore still requires the exact declaration. The Lean upgrade contract checks a shared rule's saved state and verdict across every prior input prefix and any new continuation. The Go tests cover document matching and checkpoint encoding.

### Infer added safety flags from a checkpoint

Set a positive `InferenceLimit` on a candidate and use `GenerateUpgrade`. Keep the effective declaration, including the prior safety rules in order. `MigrateMonitor` and `MigrateMonitorPair` then try to recover appended rules using the old control and flags. Progress declarations must stay unchanged. Zero keeps the default replay requirement. The limit bounds the number of reachable control and flag combinations explored over old events. If exceeded, the search returns no partial answer.

When every history for the saved key agrees, migration restores those flags. Otherwise `errors.As` with `*gotable.InferenceConflict` gives two event sequences in `Left` and `Right` with distinct extended flags. The error wraps `ErrReplayRequired`. The summary excludes progress and absolute positions, so the test is conservative. Store the latest trusted checkpoint and keep the original history whenever replay might be necessary.

[The reservation test](tests/outcomes/inference_test.go) reconstructs the hold flag for a held reservation. For a declined reservation, the original safety monitor cannot tell whether a retry occurred. Lean checks the recovered flags against replay or verifies a pair of conflicting histories for every reachable prior safety summary.

### Track pending progress during dispatch

For a declaration with progress rules, `WriteMonitor` generates `NewProgressMonitor(state, actions)` and `ResumeProgressMonitor(checkpoint)`. Supply actual results through `Observe` or `Replay`. [The order consumer](tests/rules/monitor_test.go) checks pending work across restart.

`Status()` returns one `Obligation` per progress rule in declaration order. `Pending` reports outstanding work. When `Bounded` is true, `Remaining` counts further handled steps. A repeated trigger spends a step on the earlier request. Reaching a goal clears the rule, even on its triggering transition. Refusals spend nothing. Eventual rules report whether a response is pending. A quiet system alone cannot establish a violation.

Direct progress restore requires the identical declaration. For an existing progress-only checkpoint use `gotable.MigrateProgressMonitor(previous, effective, raw)`. Keep the original write document. Rule changes require replay when their memory cannot be recovered. The supported migration keeps progress rules in the same order with identical goals, bounds and triggers. Lean checks that the saved budget represents the oldest outstanding request in the full list and that continuation agrees with uninterrupted tracking.

### Save safety and progress together

Use `audit.NewMonitorPair(state, actions)` when the table declares both kinds of rules. Feed each observed result to `Observe`. `Position()` starts at zero and counts matching observations including refusals. A divergent observation changes neither summary. Store `Checkpoint()` with the corresponding application snapshot and position in trusted storage.

```go
live, err := gotable.MigrateMonitorPair(previous, effective, raw, position)
```

For an unchanged deployment use `audit.ResumeMonitorPair(raw, position)`. Keep positions relative to the start of this stream. A pair requires its own combined checkpoint. Older standalone snapshots do not record their stream position. Migrate those separately only when your storage already guarantees a common prefix, or replay the prefix to create a pair.

The generated upgrade proof checks that preserving the modeled outstanding budget and continuing agrees with replay, including new events in the suffix. [The independent test](tests/rules/pair_test.go) checks encoding, position validation, upgrade and restart midway through a second order.

### Cover monitor memory in conformance tests

Set `FixtureLimit` on a Go table to a positive maximum number of reachable combinations of control, safety flags and progress summaries. Zero disables fixture generation. Use `Generate` and then `WriteMonitorFixtures(w)` on the same declaration. Exceeding the limit returns an error with no partial suite. The absolute log position is excluded because it does not affect dispatch.

[The order generator](tests/rules/cmd/generate/main.go) emits `monitor-cases.json`. Decode it into `gotable.MonitorSuite` and call `Check` with a fresh handler per case. Replay the supplied prefix, restore the checkpoint, and return observed memory before the final input, its dispatch and memory afterwards. `MonitorPair.Memory()` returns a copy. Keep the original checked file. The Go runner compares observations and assumes the suite has not been modified.

Lean checks replay of the generated cases and coverage of every declared input at every reachable combination, including refusals. [The Go example](tests/rules/fixtures_test.go) distinguishes the first and second paid orders and detects a deliberately forgotten obligation. They share a visible state, but their pending work differs.

### Replay the shortest failing prefix

When a safety property fails, use `errors.As` with `*gotable.Violation` to inspect the initial state, startup actions and labeled transitions. Call its `Replay` method on a fresh handler to compare the observed targets and action lists. The first failing property in declaration order wins. Breadth-first search breaks equal-length ties in event declaration order. A startup violation has an empty event list.

For an independent check, write the declaration with `Table.Write` and run the diagnostic command on it. Keep the diagnostic project separate from deployable output.

```sh
lean-go-fsm counterexample tests/gotable/invalid.json -o diagnostic > trace.json
lean-go-fsm gen diagnostic/source/GoEarlyDispatch.lean -o diagnostic-package
```

The first command writes JSON for the shortest failure and a Lean proof project. The second checks that the trace really violates the rule and every strictly shorter event stream satisfies it. The proof uses distance labels on control states paired with the remembered flag. This certificate establishes a violation. Normal generation still rejects the table.

### Check coverage before trusting a rule

A rule can hold simply because its action is never emitted. Use `report, err := table.Coverage()` or `lean-go-fsm coverage table.json`. The report includes shortest accepted event paths for states, handled events and actions. Startup actions and the initial state have zero-length paths. Refused inputs never count as event witnesses. `Vacuous` identifies rules with unreachable action or trigger labels.

Set `StrictCoverage: true` on the table to require every declared state, event and action to be reachable, including declarations outside the property set. The generated contract then proves each witness from startup. `lean-go-fsm coverage --strict table.json` writes the report and exits nonzero for missing witnesses. Omit strict mode when the alphabet intentionally includes permanently disabled events. Coverage establishes reachability of individual symbols. A reachable rule may still be redundant.

### Order actions and limit duplicate emissions

Use `gotable.ActionBefore(Release, Refund)` to require a release earlier in the ordered stream whenever a refund is emitted. A preceding action in the same dispatch counts. `gotable.AtMostOnce(Charge)` counts individual emissions, including startup and repeats within one row. Both rules span a machine lifetime. The [checkout example](tests/gotable/order.go) also requires a previous charge before any refund.

These rules constrain emitted intents. An external operation may still be retried. Keep idempotency keys at the recipient.

### Require a terminal outcome

Set `Progress: []gotable.ProgressRule{gotable.Within(3, Shipped, Cancelled)}` for a step budget. Use `gotable.Eventually(Shipped, Cancelled)` to ask for progress without choosing a limit. By default each rule starts at initialization and stops at the first listed goal. The checker considers every enabled transition, including silent loops. A cycle fails even if another edge could escape it. Refused events and elapsed time do not count.

Use `gotable.After(ConfirmPayment, gotable.Within(1, Shipped, Cancelled))` to check **every** accepted payment, including later orders. The budget starts at the resulting state. Reaching a goal on the trigger costs zero. The trigger must be reachable. A second request creates another obligation without extending the first. The model assumes the caller continues taking enabled steps while any are available. A non-goal dead end fails. A `ProgressError` includes the prefix from startup, the triggering event and the failing continuation.

Call `table.ProgressCertificates()` for the computed longest paths. Use `errors.As` with `*gotable.ProgressError` for a failing path, the problem kind and any cycle start index. A successful generated Lean proof checks a decreasing rank on all enabled edges before a goal, and an enabled successor at every reachable non-goal. This assumes the environment continues taking enabled steps. It does not require fairness among them or guarantee that an external event will arrive.

### Declare a hierarchical machine in Go

Use a [typed chart](tests/gotable/chart.go) for one active leaf with nested parents. Declare each node's ID, parent, initial child and ordered entry and exit actions. Every composite needs an immediate initial child. Each handler names its source node, event, target and ordered actions. A handled `Stay` has no target. It can suppress an inherited handler without leaving the state.

Choose `gotable.Shallow` to remember the direct child or `gotable.Deep` to remember the active leaf. Set `Resume: true` on a transition to the history owner. Before the first visit it uses the owner's initial descendant. External moves search from the leaf upward, exit inside out, emit transition actions and enter outside in.

Set `Internal: true` on a `gotable.Handler` to keep its source composite active while moving to a proper descendant. The target can be a leaf or a composite with an initial child. The handler cannot also set `Stay` or `Resume`. For example, the [handshake chart](tests/internal-moves/cmd/main.go) declares one retry for both connected leaves.

```go
gotable.Handler[string, string, string]{
    Source: "connected", Event: "restartHandshake", Target: "handshaking",
    Internal: true, Actions: []string{"resetHandshake"},
}
```

The generated Lean contract checks that the source and its history slot survive. Descendants exit inside out, then the handler runs, then descendants enter outside in. Even a retry from `handshaking` exits and re-enters that leaf. The [Go test](tests/internal-moves/handshake_test.go) restores the socket state and timer together, retries, and rejects both older timer tokens.

```go
flat, err := Transfer.Flatten()
if err != nil {
    return err
}
return flat.Generate(ctx, "transfer-model", "transfer")
```

`Transfer.Generate` combines both steps. The default limit is 4096 reachable configurations. Set `Limit` explicitly for larger models. A limit failure publishes no partial table. Configuration IDs include nonempty history slots, so reserve `__h_` in node names. The generated package exposes `InState` and preserves history in JSON snapshots. Refer to `flat.Hierarchy.Configs` for configuration IDs when adding progress goals to a flattened chart.

The generated Lean contract checks paths and initial children, startup, membership, enabledness, lifecycle action order and all future configuration traces against the Lean statechart interpreter. [The Go test](tests/gotable/chart_test.go) pauses, restores the snapshot and resumes the remembered leaf.

### Combine tuple guards with hierarchical handlers

Use [GuardedChart](tests/rules/upload.go) when a decision depends on both the active leaf and saved fields. Declare the legal data tuples in `Domain` and finite event payloads in `Inputs`. A `GuardedHandler` embeds a tuple rule and can stay, move externally, move internally to a descendant or resume a history owner. Call `Flatten()`, attach properties as needed, then generate the table.

Dispatch searches the active path from leaf to root. A failed comparison allows an ancestor to handle the same input. A matching `Refuse` stops the search, preserves the fields and history, and emits nothing. A matching `Stay` can update fields and emit actions without leaving the node. Multiple matching rows on one node are rejected. No match anywhere is a refusal.

Set `Internal: true` to keep the declaring composite and its ancestors active. The target must be a proper descendant. The selected guard applies its assignments once. All active descendants exit from the leaf up, the transition actions run, then the target path enters through its initial children. The source keeps its history slot and timer. A descendant that exits and re-enters gets a fresh timer. `Internal`, `Stay`, `Resume` and `Refuse` are mutually exclusive.

The [retry declaration](tests/guard-internal/cmd/main.go) lets a session restart a sending attempt. The generated `guardedInternalMove` claim checks the two path suffixes, source history, field updates and explicit refusals. The [Go test](tests/guard-internal/upload_test.go) checks that the handler receives attempts 1 and 2, the old attempt token is rejected and the original session deadline still fires after restore.

The generated Lean contract compares the flattened trace with a leaf-first interpreter, including acceptance, data, remembered configuration and ordered effects. [The Go upload test](tests/rules/upload_test.go) distinguishes an old attempt from a different part and restores deep history after a pause. The finite domain shares one unsigned type. This declaration uses guarded handlers throughout and has no separate timer bindings.

### Explain hierarchical guard selection

Generate an optional companion with `Upload.WriteGuardTrace(w, "trace", "example.org/policy/upload")`. Supply the import path of the machine generated from the same declaration. [The upload consumer](tests/rules/trace_test.go) uses `trace.Explain(state, event)` to get the ordinary successor, handled bit, ordered actions and a `Report`.

`Visited` lists nodes from the leaf up to the first matching node. `Checks` lists the rules for this event at those nodes, with every failed field name in declaration order. `Selected` is a one-based declaration index or zero for no match. `Disposition` distinguishes handled, refused and unmatched inputs. A matching refusal ends lookup. An input while paused may have no handler at all. Use `Table.GuardReports()` to inspect the same reports before generating a companion.

Lean checks the diagnostic rows against an independent field-by-field search and verifies that discarding the explanation preserves dispatch. The Go test compares every generated pair and repeats the key decisions after deep history restoration.

### Share one child chart across callers

[The handshake example](tests/rules/shared.go) declares a `gotable.Subchart[State, Event, Action, Port, Outcome]` with a flat parent, an ordinary child `Chart` and two call sites. Use the child's event and action lists for the entire alphabet. Map entry names to live leaves and terminal leaves to named outcomes. Each `Call` has a distinct site name, one parent command and one return destination per outcome. Optional fallback commands belong to that site. The child gets the first chance to handle an event, including a silent stay.

Call `Flatten()` and generate the resulting table. The stored control includes the site, active leaf and child history. New calls begin with empty history. A return exits the remaining child path, emits owner exit actions and takes the site's continuation in the same dispatch. Use stable site names and preserve the full snapshot. `Limit` bounds active configurations across sites and defaults to 4096. Attach policies to the composed table. A child may own one-shot timers as described below.

Lean checks the flat rows against inlining and relates every action trace to the [named-port interpreter](docs/statecharts.md#reuse-a-child-through-named-ports). [The external Go test](tests/rules/shared_test.go) restores the same child leaf at two sites, checks their distinct returns and exercises cancellation.

Set `Subchart.Executor` to [execute child and owner actions in one transaction](docs/executor.md#run-a-child-in-its-owners-transaction). The [handshake consumer](tests/child-executor/session_test.go) checks that a failed local exit preserves the calling configuration and prevents provider calls.

### Time a reusable child invocation

Declare timers in `Subchart.Child.Timers` using the child alphabet. Each timer owns its arm and cancel markers and timeout event. Parent actions and fallback commands cannot reuse them. The [timed handshake](tests/rules/timed.go) binds a five-tick deadline to a child with two callers.

Pass the flattened table's `Write` document and a fresh workflow identifier to `gotable.StartTimedCalls`. Use `Dispatch(event, now)` for ordinary commands and `Pending(timeoutEvent)` to obtain the full ticket and absolute due tick. Only `Deliver(ticket, now)` routes timeouts. The same dispatch can reach an exit and return to the original caller. Commit `Checkpoint()` and application state together before scheduling work, and resume with `RestoreTimedCalls(doc, instance, raw)`. Preserve the latest trusted snapshot and serialize access.

Each ticket binds the declaration, instance, call site, invocation, timer and activation. New invocations advance a counter that cannot wrap. The generated Lean contract checks ticket matching, retirement across later invocations, marker placement and routing. The [Go test](tests/rules/timed_test.go) compares the runtime with generated dispatch, including stale, early and duplicate deliveries across restore. The application supplies a consistent clock and scheduler.

### Attach a one-shot deadline to a Go chart

Declare a [timer](tests/rules/link.go) in `Chart.Timers` and include the reserved arm and cancel labels in `Actions` and the timeout in `Events`.

```go
handshake := gotable.Timer[State, Event, Action]{
    Owner: "connecting", Target: "closed", Delay: 10,
    Arm: "arm", Cancel: "disarm", Timeout: "expired",
}
```

Flattening appends the arm and cancellation to the owner's entry and exit actions and installs an inherited transition for the timeout. Use distinct labels for each timer. A timer's binding, including its delay, must be preserved by a compatible upgrade.

Use `handshake.Rule()` with the [deadline runtime](#declare-a-state-owned-deadline). Apply the ordered actions from startup and every dispatch, translating generated constructors to the declared labels. Give each timer and workflow pair a stable owner key. Persist the chart and deadline together. Route timeout input only through `Deliver` after validating its token and due tick. The caller supplies a clock, scheduling, storage and serialized delivery.

Lean checks the generated chart's marker placement, lifecycle order and timeout routing. The one-shot deadline contract checks due and ownership tests and retirement. [The independent restart test](tests/rules/link_test.go) exercises these pieces together with a fake clock.

### Keep a guarded upload timer across retries and restarts

In [the upload declaration](tests/guard-timers/cmd/main.go), `GuardedChart.Timers` reserves a timeout kind and two action labels per timer. Include exactly one full-width tuple of that kind in `Inputs`, such as `timeout` with values `[0, 0]`. Use its concrete label `timeoutV0V0` in the flattened table. The owner handles this input unconditionally and keeps all saved fields. A child cannot shadow it or emit its markers.

Pass the flattened table's `Write` document to `workflow, startup, err := gotable.StartTimedChart(doc, instance, now)`. Give each workflow a fresh identifier. The returned startup actions have already updated its timers. For ordinary inputs call `workflow.Dispatch(label, now)`. Schedule the token and absolute tick from `workflow.Pending("timeoutV0V0")`. Only `workflow.Deliver(token, now)` can route a timeout through this adapter. Direct calls to the generated machine expect an already authorized event.

A refusal or stay preserves the activation even when a stay updates data. Exiting retires the token. Re-entering issues a fresh one even when the flattened state label is identical. Serialize access and commit `workflow.Checkpoint()` with application changes before scheduling. Resume the latest trusted checkpoint with `gotable.RestoreTimedChart(doc, instance, raw)` and use the same clock. The checksum detects corruption. Storage must prevent rollback.

The generated Lean contract checks the selected guard's marker sequence, field preservation on timeout and one-shot callback behavior across arbitrary later events for one timer and workflow with unbounded logical ticks. The [Go consumer](tests/guard-timers/attempt_test.go) compares generated dispatch with the timer adapter after retry and restore. The Go tests also cover multiple owners and rollback on `uint64` exhaustion.

For an executor on SQLite or PostgreSQL, use the [timed SQL adapter](docs/executor-timers.md) to commit the checkpoint, next due times, local writes and external calls in one transaction.

### Preserve rules across upgrades

Use `effective, err := gotable.Upgrade(previous, candidate)` for an in-process check. To generate a proof project and checked package, call `candidate.GenerateUpgrade(ctx, previous, "upgrade", "revised")`. Keep the returned effective table as the next baseline. The [checkout example](tests/gotable/upgrade.go) adds a new way to decline payment without copying the old rules.

The checker requires the same machine identity, startup and existing state, event and action labels. It checks every old state and event pair, including prior refusals, for identical acceptance, target and action order. An incompatible pair returns a `*gotable.Change`. Hierarchical upgrades also check the existing ancestor paths in Go. Use a separate migration for renamed states.

All prior safety and progress obligations and any strict coverage requirement are carried over to the new declaration. They must hold over the expanded alphabet. A new command can therefore fail a previously declared rule even when all old commands behave identically. For chained upgrades, always use the effective declaration produced by the prior upgrade.

```sh
lean-go-fsm upgrade-go old.json candidate.json -o upgrade > effective.json
lean-go-fsm gen upgrade/source/GoCheckout.lean -o revised
```

Use separate output paths. Run the second command only after the first succeeds. The checked Lean contract includes the inherited obligations, startup, per-pair checks and agreement for every old event sequence from every old state. This concerns finite declarations and emitted intents. Check application snapshot migration and external effects separately.

### Check named tuple upgrades

`Upgrade` rejects changing the presence, names or order of tuple fields, even when the flattened transitions match. Use `errors.As` with `*gotable.FieldChange` for the first zero-based mismatch. The error wraps `gotable.ErrIncompatible`.

When a candidate uses different positions for the same names, normalize the declared chart to the baseline order before calling `Table`. For example, `candidate.InFieldOrder(previous.Tuples.Fields...)` returns a copy whose initial values, configurations, payloads, comparisons and assignments all move with their fields. This requires a permutation. Renames and changes to the field set require a separate migration.

[The Go test](tests/rules/schema_test.go) reproduces the field swap with part 1 and attempt 2. [The generator](tests/rules/cmd/generate/main.go) adds an input after normalization. The generated Lean upgrade contract checks the normalized fields, initial data, inputs and the named observation trace for every old command sequence. The Go permutation and codecs are tested separately.

## Declare a flat machine

```lean
import LeanGoFsm.DSL

fsm Light where
  states [Off, On] events [Press, Reset] actions [Click, Ring] initial Off
  transitions {
    Off on Press => On emits [Click, Ring],
    On on Reset => Off emits []
  } default stay
```

Each state/event pair has one transition. Missing and duplicate entries are compile errors. An explicit `default stay` fills missing entries with a self-loop and an empty action list. The generated Lean declarations include `Light.machine`, `Light.step` and the concrete extraction root `Light.stepResult`.

The core library defines inductive reachability, event runs, and ordered action traces. It decides four propositions with finite enumeration and kernel reduction (`by decide +kernel`).

| Proposition | Meaning |
| --- | --- |
| `never_reaches bad` | Every reachable state has `bad = false`. |
| `transition_forbidden s e` | If `s` is reachable, event `e` leaves it unchanged and emits nothing. |
| `precedes a b` | Every emission of `b` has a strictly earlier `a`, including earlier positions in the same transition. |
| `bounded_reach target n` | From every reachable state, at least one event sequence of length at most `n` reaches the target. The empty sequence is allowed. |

## Import a looplab/fsm table from Go

A service that already declares a `looplab/fsm` machine with a literal event table can use its Go table as the source for a Lean model. Put these directives next to the factory, install `lean-go-fsm` from this checkout, and run `go generate` with Lean available.

```go
//go:generate lean-go-fsm import-looplab door.go NewDoor -o model
//go:generate lean-go-fsm gen model/source/LooplabNewDoor.lean -o machine

func NewDoor() *fsm.FSM {
    return fsm.NewFSM("closed", fsm.Events{
        {Name: "open", Src: []string{"closed", "ajar"}, Dst: "open"},
        {Name: "knock", Src: []string{"closed"}, Dst: "closed"},
    }, fsm.Callbacks{})
}
```

Review the expanded rows with their original strings in `model/proof/LooplabNewDoorContract.lean`. During generation Lean checks the initial state and every state/event pair against lookup in those rows. A missing row disables the event and keeps the state. An explicit self-loop enables it. The DSL supplies an action constructor named `NoAction`, and the theorem checks that every step emits an empty action list. Go services call the generated `Initial`, `Enabled`, and `Step` functions.

The factory directly returns `fsm.NewFSM` with keyed literal event descriptors and nonempty `[]string` sources. Labels and effect IDs start with an ASCII letter and may contain letters, digits, or underscores. For a callback-free table, use an empty `fsm.Callbacks{}` and no parameters. To import notifications, give the factory a sink parameter such as `emit func(string)` and declare callbacks in this form:

```go
"enter_open": func(context.Context, *fsm.Event) { emit("recordOpen") },
```

Use `before_<event>`, `leave_<state>`, `enter_<state>` and `after_<event>`. The general keys end in `_event` or `_state`. Lean checks the generated trace against the declared notifications for every input sequence. For a synchronous dispatch with a live context and a notification-only sink, a state change visits all four phases, specific hook then general. A self-loop visits before and after. An unavailable event emits nothing. The importer rejects computed labels and duplicate keys before generation.

Before and leave callbacks can synchronously veto a dispatch with `func(_ context.Context, e *fsm.Event) { if e.Args[0].(bool) { e.Cancel(errors.New("locked")) } }`. The negated condition is also supported. A callback may emit one literal notification before the test. Supply exactly one Boolean argument to the original Go event. For the generated machine, call `Dispatch(state, event, flag)` to obtain the successor, ordered notifications and typed outcome. The lower-level `Step` projects the row assuming every callback passes. `Enabled` reports structural availability even when a callback later cancels. `Cancel_locked` preserves the literal reason ID. An accepted self-loop skips the leave and entry phases. [Looplab comparison](tests/looplab/veto_test.go)

Run `bash tests/looplab/verify.sh` to compare a generated package with looplab v1.0.3 in a separate Go module. The tests check every pair in the callback-free table and compare actual callback order on a change, a self-loop and an unavailable event. Repeating the generate directives verifies existing output. After changing a table, generate into fresh directories to review the differences. [Go factories and acceptance tests](tests/looplab)

### Import asynchronous Looplab leave callbacks

A veto-free factory can suspend a state change in a specific or general leave callback. The callback takes a blank context and a named event. It may emit one literal notification before the final unconditional `e.Async()` call.

```go
"leave_ready": func(_ context.Context, e *fsm.Event) {
    emit("hold")
    e.Async()
},
```

Use `Step` for the initiating event. Save the returned control, including a pending transition, in the normal state snapshot. `Current(state)` projects the visible Looplab source while `Pending(state)` is true. Other public events are disabled during the wait. Call `next, actions, ok := Complete(state)` to enter the destination and emit the remaining notifications. A second completion returns false and emits nothing. Reserve `completeAsync` for the generated completion operation.

The [comparison with Looplab](tests/looplab/async_test.go) exercises a silent refusal while pending, JSON restoration, two possible destinations and a self-loop. Lean checks source visibility, completion availability, single completion and the ordered trace of the modeled callbacks. Use a live context and serialize operations. Conditional suspension, context cancellation and user callback code beyond the supported notification syntax are outside this model.

## Import a qmuntal/stateless hierarchy from Go

For an existing `qmuntal/stateless` factory, add these directives alongside the function and run `go generate`. The second command checks the Lean proofs and writes a Go package with `Initial`, `InState`, `Enabled` and `Step`.

```go
//go:generate lean-go-fsm import-stateless link.go NewLink -o model
//go:generate lean-go-fsm gen model/source/StatelessNewLink.lean -o machine

func NewLink() *stateless.StateMachine {
    sm := stateless.NewStateMachine("offline")
    sm.Configure("offline").Permit("connect", "connected").Permit("recover", "open")
    sm.Configure("connected").InitialTransition("negotiating").Permit("disconnect", "offline").Ignore("heartbeat")
    sm.Configure("negotiating").SubstateOf("connected").InitialTransition("hello")
    sm.Configure("hello").SubstateOf("negotiating").Permit("ready", "open")
    sm.Configure("open").SubstateOf("connected").Ignore("disconnect").Permit("retry", "negotiating")
    return sm
}
```

From `offline`, `connect` enters `connected → negotiating → hello`. The explicit `recover` target goes directly to `open`. The nearest declaration handles a trigger. On `disconnect`, `hello` inherits the transition to `offline` and `open` accepts the trigger and stays put. Both also inherit the ignored `heartbeat`, which keeps the current leaf and emits no actions. In `offline`, `heartbeat` is disabled.

The importer reads a factory that creates and returns one machine. It takes either no arguments or one named notification sink of type `func(string)`. Its name starts with an ASCII letter and may contain letters, digits and underscores. Use literal UTF-8 string labels and declare at least one trigger with `Permit`, `PermitDynamic`, `PermitReentry`, `InternalTransition` or `Ignore`. Chain configuration calls, or bind a configuration to a local with `:=`. Start the machine in a leaf. A composite used as a destination needs an `InitialTransition` to one immediate child, continuing to a leaf. A composite used only for grouping needs no default. An invalid child, an incomplete entry chain, unsupported callback bodies, conflicting declarations and cycles produce source-located errors.

The proof contract retains the factory's original parents, initial children, permits and ignores. Lean checks that each destination enters a unique leaf, that explicit leaf targets enter themselves, and that dispatch agrees with those declarations for every event trace, including final state, ancestry membership, enabled triggers and emitted actions. Run `bash tests/stateless/verify.sh` to generate into a separate Go module, compare every leaf and trigger with Stateless v1.8.0 using `go test`, and exercise invalid imports. [Go fixture and comparison](tests/stateless)

For guarded factories without `SetTriggerParameters`, dispatch each trigger with one Go `uint8` argument. The guard syntax uses Go’s predeclared types. The importer checks package files, including build-tag variants, for shadowing declarations. Supply inline guards to `Permit`, `PermitReentry` or `Ignore` with the signature `func(_ context.Context, args ...any) bool`. Compare `args[0].(uint8)` or `args[0].(byte)` with integer literals from 0 to 255 using `==`, `!=`, `<`, `<=`, `>` or `>=`. You can bind the argument to a local with `:=`, join comparisons with `&&`, or pass several guards to the same declaration. A failed child guard lets the parent handle the trigger. A matching child ignore accepts it and keeps the active leaf. The importer reports the first overlapping byte for conflicting declarations at one node.

In the three-trigger example, `input := model.InputScore(3)` constructs a scored trigger. A factory with just one declared trigger exposes its byte as `input := model.Input{Field0: 3}`. Use `model.EnabledTrigger(state, input)` to check it and `model.StepTrigger(state, input)` to dispatch it. The low-level `Step` and `Enabled` operations work on synthetic route IDs. The guarded proof contract checks local uniqueness for every byte, selection of the nearest eligible declaration, and agreement on each acceptance bit, final leaf and ordered actions for every finite input sequence.

Call `model.PermittedTriggers(state, value)` to list the original public names accepted for a byte. An eligible ignore appears even when dispatch stays in the same leaf. The registered Lean claims prove that every returned name belongs to an accepted input, every accepted input appears, and the names are unique and sorted by UTF-8 bytes (Go string order). From `review`, byte 2 offers `["hold", "score"]` and byte 4 offers `["hold"]`. The external Go test compares both dispatches, ancestor membership and all 768 public trigger sets with the upstream factory. [Guarded factory](tests/stateless/guarded.go) · [Go comparison](tests/stateless/guarded_test.go)

A `PermitDynamic` selector can return a different literal destination for each byte. Give it the signature `func(_ context.Context, args ...any) (stateless.State, error)`. Use the same comparisons and optional byte binding as a guard. Each `if` arm returns a destination with `nil` error. Use a final return or a total `else` arm. Constant selectors can use unnamed parameters. Every returned label must name a state already present in the factory, including states configured later. Declare an otherwise unused leaf with `sm.Configure("name")`. Unsupported calls, computed labels and error-returning branches have source-located diagnostics.

The triage factory inherits a selector that sends scores below 32 to manual review, 32 through 199 to the initial leaf of a nested queue, and 200 through 255 to escalation. On manual review, a child declaration overrides score 32. The proof contract interprets the original comparisons, checks that exactly one return site matches each byte, and relates the generated dispatch to the selected destination and its unique entry leaf. The Go test compares public trigger sets, acceptance, successors and ancestry with Stateless v1.8.0 at all four reachable leaves. [Triage factory](tests/stateless/dynamic.go) · [Go comparison](tests/stateless/dynamic_test.go)

### Import lifecycle notifications and re-entry

Use inline `OnEntry` and `OnExit` callbacks that call the factory's sink with literal labels and return nil. The importer reads declarations without executing application code. The generated action list tells the Go caller which notifications to deliver.

```go
func Session(emit func(string)) *stateless.StateMachine {
    sm := stateless.NewStateMachine("open")
    sm.Configure("open").
        OnExit(func(context.Context, ...any) error { emit("stop"); return nil }).
        OnEntry(func(context.Context, ...any) error { emit("start"); return nil }).
        PermitReentry("retry")
    return sm
}
```

Firing `retry` emits `Stop` then `Start`. A leaf re-entry keeps its parent active. An inherited parent re-entry exits through that parent and follows its initial children. Repeated callbacks keep their registration order. Ignore remains silent. Creating the machine does not run entry callbacks. Named callback references, computed notification labels, callback control flow, error returns and additional calls are rejected.

The generated Lean contract derives the expected action trace from the declared callbacks, parents, destinations and initial children. The [separate Go test](tests/stateless/lifecycle_test.go) compares each leaf and trigger with Stateless v1.8.0. Run `bash tests/stateless/verify-lifecycle.sh` to include all 256 byte values of a guarded re-entry.

Use `OnEntryFrom("login", callback)` or `OnExitWith("logout", callback)` to bind a notification to a literal trigger. The importer keeps unconditional and matching notifications in registration order at each visited node. Guarded routes use the original public trigger. In [the session factory](tests/stateless/lifecycle.go), login and recovery enter the same nested leaf but produce different notifications. The generated Lean reference filters callbacks by trigger independently of the expanded rows.

### Import internal actions from Stateless

Use an `InternalTransition` with an inline notification callback and optional byte guards. [The heartbeat example](tests/stateless/heartbeat.go) lets a child handle some values and inherit others.

```go
sm.Configure("session").InternalTransition("beat",
    func(context.Context, ...any) error { emit("heartbeat"); return nil },
    func(_ context.Context, args ...any) bool { return args[0].(uint8) < 255 },
)
```

The callback must emit one or more literal labels to the factory sink and return nil. A selected internal transition keeps the current leaf and emits the callback's labels once in order. It skips entry and exit hooks. Ignore has an empty log. Re-entry runs the lifecycle callbacks. The generated Lean contract checks the internal action against the selected declaration and checks the resulting trace. [The Go comparison](tests/stateless/heartbeat_test.go) exercises all 256 byte values at each of two leaves.

### Import trigger-specific signatures

Declare literal `SetTriggerParameters` calls before configuring handlers. [The review factory](tests/stateless/signatures.go) accepts a scored trigger and a parameterless reset.

```go
sm.SetTriggerParameters("score", reflect.TypeOf(uint8(0)), reflect.TypeOf(false))
sm.SetTriggerParameters("reset")
```

Once signatures are enabled, a trigger can take no argument, one byte, one Boolean, or one byte followed by a Boolean. Undeclared triggers in that factory are parameterless. Use inline byte comparisons and Boolean assertions such as `args[0].(uint8) >= 128 && args[1].(bool)`. Negation is supported. The importer rejects a mismatched argument position, unsupported type, duplicate declaration or ambiguous guard.

Use the generated `InputScore(value, verified)` and `InputReset()` constructors with `EnabledTrigger` and `StepTrigger`. For a dynamic caller, `BindTrigger(name, args...)` returns the input and a Boolean. Check the Boolean before dispatch. Unknown names, incorrect arity and mismatched Go types return false. A single-variant input may be a record. The binding operation works for either representation. `TriggerName` recovers the original label. The uniform byte `PermittedTriggers` API requires a factory without per-trigger signatures.

Lean checks the modeled payload round trip, original UTF-8 labels, local guard uniqueness, dispatch and trace agreement. The [Go test](tests/stateless/signatures_test.go) compares all 512 byte and Boolean combinations and 128 resets with Stateless v1.8.0 and rejects malformed dynamic inputs.

### Generate guard boundary cases

```sh
lean-go-fsm guard-fixtures tests/stateless/dynamic.go Triage > boundaries.json
lean-go-fsm guard-fixtures tests/stateless/signatures.go Review > review.json
```

The command reads a guarded Stateless factory without running it. It collects literals from guards and nested selectors, adds each in-range neighbor and the byte extrema, then sorts and deduplicates. For a uniform byte input, decode the v1 JSON into `fsmtest.GuardSuite`. Each case starts from the initial leaf. Replay its setup, then compare the final trigger's availability and destination. Setup uses a shortest path over the selected values. The generator rejects a dispatch interval with no representative.

The [triage test](tests/stateless/boundaries_test.go) compares all 64 probes against the original Go factory. For the thresholds 32 and 200 the suite uses 0, 31, 32, 33, 199, 200, 201 and 255. Each reachable leaf and public trigger contributes one probe for each of these values.

For factories with trigger signatures, decode `lean-go-fsm/guard-fixtures/v2` into `fsmtest.TypedGuardSuite`. Each class fixes a trigger and its optional Boolean. The byte boundaries for that trigger split its domain into intervals from `value` inclusive to `limit` exclusive. The lower bound is the witness. A trigger without a byte has one class per legal argument list. An omitted field means the argument is absent, so zero and false remain explicit. Pass `step.Trigger, step.Args()...` to `BindTrigger` and check the result before dispatch.

The imported Lean contract checks that the classes partition legal inputs, every member selects the same declaration route as its witness (including inherited handlers and refusals), and every reachable leaf has an enabled setup for each probe. The [Go consumer test](tests/stateless/signature_fixtures_test.go) replays the JSON against the generated package and Stateless. Review has 11 classes and 22 traces, including scores 127 and 128 with both Boolean values and a parameterless reset from each leaf.

For data-dependent bounds, call `fsmtest.BoundaryValues(data.Attempt)` with unsigned Go values. Combine independent field lists as in the [upload test](tests/consumer/upload_boundaries_test.go). The [Lean contract](examples/approval/proof/GuardBoundaries.lean) checks domain bounds and representative coverage of the six literal comparisons. This assumes all relevant thresholds were supplied. Arithmetic and comparisons between varying fields require separate analysis.

## Hierarchical machines

Define a statechart in Lean and compile it to a flat transition table. Named handlers are searched from leaf to root. When all decline an external event, the nearest eligible wildcard handles it. An external transition emits exit actions, transition actions, then entry actions. An empty history slot can enter a separate descendant leaf on cold resume. A shallow history slot remembers the direct child. A deep slot remembers the leaf, so a paused upload waiting for acknowledgement can resume without sending the part again. The flattening theorems cover every run and its ordered actions. [Statechart semantics and extraction](docs/statecharts.md)

Use `Final`, `Done` and `Always` on a [Go chart](tests/go-completion/cmd/main.go), or a Lean `CompletionChart`, to finish a child and follow automatic transitions in one `Start` or `Step` call. The checkout's last validation returns `ReadyToCharge` and all five actions in order. Lean checks that the internal steps terminate and produce a unique stable result. [Completion semantics](docs/statecharts.md#settle-a-final-child-and-automatic-transitions) · [Go consumer test](tests/consumer/completion_test.go)

A `RaisedChart` lets actions raise named internal events. Checkout's `VerifyAndAudit` raises A then B, and A raises C. The same Go `Step` finishes validation and returns the A, B and C effects in order. A queued external cancel runs in the following dispatch. [FIFO semantics and rank](docs/statecharts.md#raise-internal-events-in-one-dispatch) · [Go mailbox test](tests/consumer/completion_test.go)

A `Subchart` gives a hierarchical child named entry and exit points. Provisioning and reconnect enter the same handshake through `fresh` or `resume`. Success registers a device for provisioning and restores traffic for reconnect. After a JSON restore, cancel in the proof phase unwinds the handshake and closes the socket before taking the caller’s cancellation route. In the hello phase the child consumes cancel and keeps its socket. [Subchart composition](docs/statecharts.md#reuse-a-child-through-named-ports) · [Go acceptance test](tests/subchart/device_test.go)

## Typed inputs and guards

An `InputPolicy` classifies a typed input using the current application data and updates that data after each event. Its total Lean functions cover every payload. `Machine.classified_trace` proves that the finite control model preserves the final control state and ordered actions for every typed input stream. Keep the membership checks in Lean so extraction includes them.

For Go extraction, define concrete `Input` and `Data` types and select a monomorphic `stepInput` root returning a record with `state`, `data`, and `actions`. The generated `StepInput(state, data, input)` returns the three updated values. Persist both the control state and application data together.

### Check a guarded choice before generating Go

Use `guarded_choice` in a typed classifier to check named guards over a finite list of inputs. This approval table covers the entire range of a Go `uint8`.

```lean
import LeanGoFsm.GuardedChoice

-- Inside namespace Approval, where Event has Review, Approve and Ignore.
def scores : List UInt8 := (List.range 256).map UInt8.ofNat

guarded_choice decision (score : UInt8) : Event where
  exclusive over scores
  | review if score < 70 => .Review
  | approve if 70 ≤ score => .Approve
```

In `exclusive` mode, Lean proves that the guards are pairwise disjoint and that lookup returns a branch for every declared input. Changing `<` to `≤` reports `overlap at score=70 (review, approve)`. Changing the second guard to `70 < score` reports `gap at score=70`. An optional final `| _ => value` covers inputs that match no guard. In `ordered` mode, guards may overlap and the first matching row wins. Both modes check coverage and report the first failing input in domain order.

Call `decision score .Ignore` inside `stepInput`. The last argument supplies a result for unmatched inputs outside the declared domain. `decision.valid` proves coverage on that domain, and `decision.first_match` proves the selector agrees with first-match lookup and its fallback for every input. The approval model also proves every Go byte belongs to its domain.

Run `bash tests/approval/verify.sh` to reject both invalid tables, generate the repaired model, and compare its selected branch, next state and output with a separate Go handler at scores 69, 70 and 71. [Approval model](examples/approval/source/Approval.lean) · [Proof contract](examples/approval/proof/ApprovalContract.lean) · [Go comparison](tests/approval/handler_test.go)

### Route a policy fault to an error state

A deployment gate accepts the policy service’s result as an event. From `Staged`, `Allow` publishes the release, `Deny` queues a review, and `Unavailable` enters `Error` and emits `ReportUnavailable`. The service call stays outside dispatch. [Deployment model](examples/deploygate/source/DeployGateModel.lean)

To use the ordered selector in another model, include `FaultChoice.lean` in its source directory and import `FaultChoice`. A guard returns `pass`, `miss` or `fault code`, with a `LeanGoFsm.Fintype` for the fault codes. `FaultChoice.select` takes the first passing row, continues on a miss, and returns the first selected fault to the error route. With only misses it returns the fallback. The proof contract establishes agreement with the Boolean selector whenever every guard at that input is fault-free. [Selector](examples/deploygate/source/FaultChoice.lean) · [Proof contract](examples/deploygate/proof/DeployGateContract.lean)

For parallel regions, `FaultChoice.dispatch` evaluates proposals against one snapshot. If a region selects a fault, the dispatcher runs the error route against that original snapshot. In the Go consumer test, a restored sibling has release notes ready. An allowed release publishes both the notes and the release. With an unavailable policy, the notes stay ready and the only emitted action is `ReportUnavailable`. Run `go -C tests/consumer test -run Deployment -v .` to exercise both paths. [Consumer test](tests/consumer/deploygate_test.go)

### Explain a rejected typed input

Use `ExplainInput` when a Go handler needs to tell its caller why a command was rejected. For an upload awaiting acknowledgement of part 42, attempt 8, the handler can inspect a rejection directly.

```go
report := upload.ExplainInput(state, data, upload.InputAck(41, 7))
if report.Reason == upload.RejectionReasonWrongPart() {
    // The acknowledgement belongs to another part. No effects were emitted.
}
```

The upload checks command availability first. For an available acknowledgement it checks the part, then the attempt. Part 42 with attempt 7 returns `StaleAck`, attempt 9 returns `FutureAck`, and attempt 8 returns `None` and emits `CancelTimer` followed by `Commit`. `report.Accepted()` agrees with `EnabledInput`. Use `report.State`, `report.Data` and `report.Effects` as the dispatch result.

To opt in, select the `explainInput` and `bindEffect` roots in your proof contract. Define `explainInput state data input` to return a record with a `reason` and a `result` containing `state`, `data` and `actions`. Use a `RejectionReason` enum with a `None` constructor for acceptance and named constructors for your rejection codes. The upload contract proves each code's predicate, equality with ordinary dispatch including bound effect arguments and order, and that rejected inputs preserve state and data and emit no effects. [Upload proof contract](examples/upload/proof/UploadContract.lean) · [Go handler acceptance test](tests/consumer/uploadhandler/explain_test.go)

### Emit effects with typed arguments

Define a concrete Lean `Effect` for the values your caller will execute. Select the `stepInput` and `bindEffect` roots to generate `StepEffects(state, data, input) (State, Data, []Effect)`. The binder receives the source state and data, the input, the destination state and data, and one action. It runs for each action in emission order. The upload binds `CancelTimer` to the previous attempt and `ArmTimer` to the resumed attempt. Its proof contract checks the arguments and proves that erasing them recovers the ordered action trace. [Upload model](examples/upload/source/Upload.lean) · [Consumer test](tests/consumer/effects_test.go)

For entry actions, select `startResult` and `bindInitialEffect` to generate `StartEffects(data) (State, []Effect)`. The initial binder takes the starting state, initial data, and action. Use this operation when creating an instance. Restoring a snapshot resumes delivery of its saved effects.

## Inspect a machine from Go

`Step` consumes an event and returns a state and ordered actions. A proof contract can expose additional roots for initialization and inspection. `Initial()` gives the initial state. For a hierarchical machine with startup effects, `Start()` returns the initial state and its entry actions. Call it once for a new instance. [Statechart startup and restore](docs/statecharts.md)

Select the `enabled` root for `Enabled(state, event)`. A rule explicitly staying in place is enabled. An implicit default reports false.

Select the `inState` root for `InState(state, node)`. A flat machine has a node for each state. A hierarchy can expose its ancestors and leaves by supplying `chart.nodePaths` when specializing the machine. For example, `InState(s, upload.NodeTransfer())` is true while sending or waiting for an acknowledgement and false while paused.

Select the `enabledEvents` root to generate `EnabledEvents(state) []Event`. It lists each explicitly handled event kind once, in model declaration order, including inherited handlers. An empty list means the state handles no events. A particular payload can still fail its guard.

Select the `explainResult` root on a chart with a specialized explanation table to generate `Explain(state, event)`. In rollout, an operator can see that abort suppressed the target update because both handlers would exit `TargetDown`. The report preserves the ordinary state and ordered actions and records each action's origin. [Explain a rollout review](examples/rollout/README.md#explain-a-rollout-review)

For a typed model, define `enabledInput state data input := enabled state (classify data input)` and select the `enabledInput` root. Go callers can then use `EnabledInput(state, data, input)` before dispatch. The upload model proves this query agrees with the innermost handler selected for every state, payload and data value.

## Independent machines

`left.product right` composes two flat Lean machines. Its state is a pair. A `Sum.inl` event updates the left component and a `Sum.inr` event updates the right. Actions carry the same side tag and retain their emission order. From any starting pair, `Machine.product_runFrom_left` and `Machine.product_runFrom_right` prove that each projected state and action trace equals the standalone run on that component’s events.

To extract the pair, import `LeanGoFsm.ProductTable`, build a table with `left.productTable right`, and pass it to `specialize_fsm`. Supply a handler predicate for each component and prove its disabled events stay put and emit nothing. Choose distinct symbolic names for pair states, routed events and routed actions. The generated package uses the ordinary `Step` API and saves one pair-state ID in the v1 snapshot. The table enumerates the Cartesian product of the component states. The flat components start at their declared initial states with an empty action list. [Lean example](tests/Product.lean)

The [rollout example](examples/rollout/README.md) uses one product snapshot to track a pod’s container readiness and load-balancer target health. Go callers can inspect `InState(state, NodeBothReady())` and act on `BecameReady` or `LostReady` when that result changes. Restoring a ready snapshot and replaying the last healthy observation emits nothing. A subsequent loss and recovery emits both readiness actions in order.

### Apply one observation to both components

Use `left.syncProduct right toLeft toRight` when one input supplies an event to each machine. Both projections read the same input. The returned pair contains both results, and the action list contains the left actions in order followed by the right actions in order. Applying `onChange` to this machine evaluates a predicate across the complete step. The two `syncProduct_runFrom` projection theorems cover every starting pair and input stream. For extraction, pass `syncProductHandlers` to `toFlatTable`. An observation is enabled when either component has an explicit handler. [Lean product API](Lean/LeanGoFsm/Product.lean)

### Complete a parallel parent

Use `ParallelCompletion` when several regions must finish before a parent can emit its completion action. Supply a region machine and an `allFinal` predicate over its committed state. For a synchronous product, each observation first updates both regions and emits their actions in declaration order. The parent then tests the full pair. The generated state holds either the active pair or the completed parent. Restoring a completed activation preserves its terminal state. Call `Start` for a new activation.

For the release example, the Go handler sees the following results in one `release.Step(state, event)` call.

| Starting state | Observation | Next state | Ordered actions |
| --- | --- | --- | --- |
| Waiting | Approve both | Published | BuildApproved → SecurityApproved → Publish |
| SecurityOnly | Approve build and reopen security | BuildOnly | BuildApproved → SecurityReopened |
| BuildOnly | Approve security | Published | SecurityApproved → Publish |
| Published | Approve both again | Published | None |

Lean proves that every prefix with an unfinished region emits only region actions, that the first all-final observation appends one completion, and that later observations emit nothing for that activation. The Go test restores the public JSON state between observations. [Parallel completion proofs](Lean/LeanGoFsm/ParallelCompletion.lean) · [Release model](examples/release/source/ReleaseModel.lean) · [Go acceptance test](tests/consumer/release_test.go)

## Emit actions on predicate changes

Use `m.onChange p` when a caller needs to act on a Boolean condition entering or leaving the true state. Each step emits the original actions in order, then `PredicateChange.becameTrue` or `PredicateChange.becameFalse` if the condition changed. The state already contains everything needed to compute the next crossing after restore.

To generate a Go package, specialize `(m.onChange p).toFlatTable (handlers.onChange p) stateName eventName actionName`. Supply public names for the base and crossing actions. The Lean run theorems recover the original state and ordered actions and identify every crossing from the supplied starting state. [Predicate-change proofs](Lean/LeanGoFsm/OnChange.lean)

## Persist a state

Pass the public state directly to `encoding/json`. Its snapshot records a schema version, machine name, and fully qualified Lean state constructor. Restore with `json.Unmarshal(data, &state)`, check the returned error, then pass the restored state to the runner. Reordering constructors preserves existing snapshots. Renaming a constructor or machine requires an application migration. Older `{}` encodings lack a state identifier and are rejected.

For a flat event loop, pass an initial or restored state, the generated `Step`, and an optional save hook to `runner.New`. `Dispatch` calls the hook with the proposed transition. On a save error the caller receives no actions and can retry from the previous state. The application serializes calls to the runner. [Go runner](runner/runner.go)

To keep other runs moving when a worker encounters an incompatible command, use [StepOrBlock and durable command recovery](workflow/README.md#isolate-a-failed-command) on SQLite or PostgreSQL.

For PostgreSQL, [pgworkflow](pgworkflow/README.md) accepts a Go `*sql.DB` and a pure dispatch function. Workers lock one instance at a time, commit a command receipt with its snapshot and ordered intents, and lease effects separately. Run `bash tests/postgres/verify.sh` to compare a generated connection workflow with SQLite using a temporary PostgreSQL cluster.

For a service that must recover pending effects, open one SQLite database per model with `sqliteoutbox.Open`. In the transaction that saves the next snapshot, call `Enqueue` with the instance ID, transition version, and encoded effects in emission order. Workers can call `DeliverAny` after restart and pass the stable action ID to an idempotent destination. [Shared SQLite outbox](sqliteoutbox)

For commands that clients can retry, call `queue.ApplyOnce(ctx, instanceID, commandID, inputIdentity, apply)`. Encode the command name and all arguments in a stable identity. The callback checks the expected version, writes the snapshot and enqueues its effects using the supplied transaction, then returns the new version. A matching retry returns the original committed version even after later commands. Different input under the same key returns `sqliteoutbox.ErrCommandReuse`. A failed transaction leaves the key available. Order payments and approval-gated deployments both use per-command receipts. [Order store](examples/order/durable/store.go) · [Deployment store](examples/deploy/durable/store.go) · [External Go consumer tests](tests/consumer/command_receipts_test.go)

The order example retries a charge after the processor accepted it and the worker exited before acknowledgement. The refund waits for that charge. The upload example uses the same queue and recovers acknowledgement deadlines alongside its snapshot. [Order worker and crash test](examples/order/durable) · [Upload worker](examples/upload/durable/README.md)

Use `effectpayload.Encode` to write JSON arguments with a wire version and `effectpayload.Decoders[T]` to read older versions into your current type. The upload worker can drain timers queued by alpha.14. If the oldest effect uses an unknown version, delivery returns `*effectpayload.UnknownVersionError` and preserves that upload’s queue in order. [Worker upgrade test](tests/upgrade/outbox.sh)


### Durable mailbox admission

For an HTTP endpoint that acknowledges work before dispatch, call `Admit(ctx, instanceID, commandID, input)` and return HTTP 202 after it succeeds. Use a stable encoding of the complete input. A matching retry returns its original per-instance sequence and indicates whether a receipt has committed. Reusing the ID for different input returns `ErrCommandReuse`.

Call `LookupCommand(ctx, instanceID, commandID)` to poll that ID. The returned admission reports `OutcomePending`, `OutcomeAccepted`, `OutcomeRefused` or `OutcomeUnknown`. A missing ID returns `found == false`. The decision-aware callbacks for `ConsumeNextWithDecision` and `ApplyOnceWithDecision` return `CommandDecision{Version: version, Accepted: accepted}`. Version-only callbacks and historical receipts report `OutcomeUnknown` on commit. A synchronous receipt has sequence zero until admitted. [Durable order example](examples/order/durable/README.md)

A worker calls `ConsumeNext` for the instance. Its callback writes the snapshot and ordered outbox intents using the supplied transaction and returns the new version. SQLite commits the receipt with those writes. Failed work remains at the head. Competing workers serialize their commits, and new direct order dispatches return `ErrCommandPending` until the queue drains. A retry of an already committed ID still returns its receipt. Admission history and receipts live for the instance’s lifetime. Outbox delivery happens after dispatch and can retry. [Order adapter](examples/order/durable/store.go) · [Crash and concurrency test](tests/consumer/mailbox_admission_test.go) · [Lean contract](examples/order/proof/DurableAdmission.lean)

## Dispatch from concurrent Go callers

Share one `runner.NewMailbox` per machine instance when HTTP handlers, timers or other goroutines submit commands concurrently. Each `Submit` assigns a sequence number and returns a receipt as soon as the event enters the queue. A worker processes events in that order and exits when the queue empties.

```go
orders := runner.NewMailbox(restoredState, order.Step, save)

// In a request handler sharing orders with other callers.
receipt := orders.Submit(order.EventPay())
state, actions, err := receipt.Wait()
```

`Wait` returns the committed state at that command’s position. On a save error it returns the previous state, an empty action slice, and the hook’s error. The next command starts from that state. `orders.State()` can read the last published state while a save is blocked. The queue is in memory. Use the save hook to persist actions with the state when delivery must survive a restart.

Lean proves that after every modeled execution prefix, processed events followed by pending events equal the admission sequence. The published state and actions in receipt order equal a serial run of the successfully saved commands. Go synchronization and the order in which callers execute external effects are outside the proof. The Go race test blocks a save, admits two competing callers, and checks their individual results against the generated order machine. [Lean mailbox model](Lean/LeanGoFsm/Mailbox.lean) · [Go acceptance test](runner/mailbox_test.go)

### Close a mailbox on a final state

Use `runner.NewTerminalMailbox` when a workflow has final states after which further commands are meaningless. Pass the same arguments as `NewMailbox` plus a predicate over the committed state. Once a command's save succeeds and its next state is final, the mailbox closes. That command's receipt reports `Terminal() == true` with its own actions. Every command admitted later receives the final state, no actions and `runner.ErrClosed`, and its receipt is terminal too. Neither step nor save runs for it. A failed save leaves the mailbox open, so the next command runs from the previous state. A mailbox restored in a final state starts closed. `Closed()` reports the current status.

```go
final := func(s order.State) bool { return s == order.StateDelivered() || s == order.StateCancelled() }
orders := runner.NewTerminalMailbox(restoredState, order.Step, save, final)

receipt := orders.Submit(order.EventCancel())
state, actions, err := receipt.Wait()
if receipt.Terminal() {
    // Stop routing commands to this order.
}
```

Lean proves that the receipts of a finite admitted sequence split at the first successfully saved command that reaches a final state. Earlier receipts are open. The committing receipt carries its own actions and the terminal flag. Each later receipt keeps the final state and has no actions. A failed save leaves the mailbox open, and a mailbox restored in a final state closes every command. The order contract instantiates these results with Delivered and Cancelled as final states. The Go consumer blocks the Cancel save, queues Pay, Ship and Cancel behind it, and checks receipt order, a single `CloseOrder` and terminal results. A fresh process then restores the saved state and gets terminal results without calling step or save. With a failed Cancel save, the queued Pay and Ship still run and Deliver later closes the mailbox. Run `go -C tests/consumer test -race -count=1 -run '^TestOrderMailbox' .`. [Lean mailbox model](Lean/LeanGoFsm/Mailbox.lean) · [Order contract](examples/order/proof/OrderContract.lean) · [Go acceptance test](tests/consumer/terminal_mailbox_test.go)

## Declare a state-owned deadline

A connection gives each handshake ten seconds to complete. Its chart emits the arm action on entry and the cancel action on exit. Restarting a handshake emits cancel followed by arm, so an already queued delivery carries the old activation. Declare the rule with the chart's generated Go constructors.

```go
rule := deadline.Rule[connection.Action, connection.Event]{
    Arm: connection.ActionArmHandshakeTimer(), Cancel: connection.ActionCancelHandshakeTimer(),
    Delay: 10, Timeout: connection.EventClose(),
}
```

Create one `deadline.New(owner)` per instance and deadline, using a stable, unique owner key. Feed each step's ordered actions to `rule.Apply` with the current clock tick. Commit the returned snapshot together with the chart state, then schedule the token and absolute due tick returned by `Pending`. On restart, restore both from JSON and schedule the saved due tick. All workers must use the same clock epoch and tick unit.

Serialize `rule.Deliver` with chart dispatch. An accepted token returns the timeout event once, at or after its due tick. Dispatch that event and commit consumption together with the resulting chart state. Early, stale and duplicate deliveries leave the session unchanged. The connection maps expiry to `Close`, which takes a handshaking connection to `Closing`. [Connection implementation](examples/connection/handshake.go)

Lean proves the due and ownership check, retirement after consumption across arbitrary future inputs, and preservation of the remaining time and future responses across a modeled restore. Go exercises the JSON codec and worker restart. Run `go -C tests/consumer test -count=1 -run '^TestHandshakeDeadlineAfterRestart$' .` to check delivery just before, exactly at, and after the saved deadline. [Lean contract](deadline/proof/OneShotContract.lean) · [Fake-clock restart test](tests/consumer/deadline_test.go)

### Restore several named deadlines from SQLite

An upload can have a 30-second lifetime and a 10-second retry for the current ACK wait. Use `sqlitedeadline.Install(ctx, tx)` when opening the database. Its two tables can share a database with the existing upload ACK adapter and the SQLite outbox. The application chooses which adapter owns each timer.

On state entry, allocate an owner in the same transaction as the workflow transition. Save the owner with the workflow snapshot and publish a token to the timer service only after commit. Pass an absolute `uint64` clock tick to `Arm`. It accepts the entire unsigned range. Use the same epoch and tick unit on every worker.

```go
waiting, err := sqlitedeadline.Enter(ctx, tx, uploadID, "AwaitingAck")
if err != nil { return err }
retry, err := sqlitedeadline.Arm(ctx, tx, waiting, "retry", dueTick)
if err != nil { return err }
```

Arming the same name again gives it a fresh generation. `Cancel(ctx, tx, waiting, "retry")` removes that name. `Exit(ctx, tx, waiting)` retires every name in the activation. A later entry gets a fresh owner. SQLite allocates positive signed 64-bit identities and reports exhaustion when it cannot allocate another.

On startup, `Next(ctx, tx, uploadID)` returns the original due tick of the earliest pending timer. For equal ticks, the earliest committed arm goes first. Consume the selected token, dispatch its workflow input and record its effects in one transaction. A callback for a future, obsolete, consumed or later-ordered timer returns false. Run `Next` again after a successful delivery to drain timers that became overdue during downtime.

```go
fired, err := sqlitedeadline.Consume(ctx, tx, retry, now)
if err != nil || !fired { return err }
return advance(ctx, tx, session, upload.InputTimeout(session.Data.Attempt))
```

Lean proves key isolation, activation-scoped exit, due ordering, silence after consumption and preservation of the logical trace across restore. The Go consumer runs the generated upload workflow through SQLite restart, a lost commit reply, an outbox write failure and concurrent callbacks. [Named deadline contract](deadline/proof/NamedDeadlineContract.lean) · [SQLite API](sqlitedeadline/deadlines.go) · [External Go consumer](tests/consumer/named_deadlines_test.go)

### Restore a recurring deadline

Use a `RecurringRule` for work such as sending a heartbeat while a device is online. The period is captured on entry. A missed interval coalesces with any later missed intervals into one event.

```go
rule := deadline.RecurringRule[string, string]{
    Arm: "start", Cancel: "stop", Period: 10, Tick: "heartbeat",
}
s, err := rule.Apply(deadline.NewRecurring("device/42/heartbeat"), []string{"start"}, 100)
if err != nil { return err }
first, _ := s.Pending() // schedule first.Due at tick 110
// After an outage, restore s from JSON and deliver the queued occurrence.
s, event, fired, err := rule.Deliver(s, first, 137)
if err != nil { return err }
if fired { handle(event) }
next, _ := s.Pending() // next.Due is 140
```

Persist the returned snapshot and the chart's response together before scheduling the next occurrence. Deliveries identify the owner, activation and due tick. Replaying an occurrence after delivery or re-entry therefore leaves the chart unchanged. A zero period on entry fails. If an activation or the next due tick exceeds `uint64`, the rule returns `deadline.ErrExhausted`, preserves the snapshot and emits no event. The Go consumer restarts in a new process and exercises late, early, duplicate and cancelled deliveries. [Lean contract](deadline/recurring/proof/RecurringContract.lean) · [Go restart test](tests/consumer/recurring_deadline_test.go)

## Defer incoming commands during a handshake

Use `deferqueue.Policy` when a service must save selected inputs until it leaves a holding state. Supply a queue capacity, a state predicate, a predicate for deferrable commands, and the service's pure step function. A connection can hold configuration changes during a handshake and still process the `Ready` signal when the queue is full. [Go policy](deferqueue/queue.go)

```go
policy := deferqueue.Policy[connection.State, ClientInput, ClientEffect]{
    Capacity:   2,
    Holding:    func(s connection.State) bool { return connection.InState(s, connection.NodeHandshaking()) },
    Deferrable: func(e ClientInput) bool { return e.Kind == "configure" },
    Step:       stepClient,
}
next, deliveries, err := policy.Dispatch(saved, input)
```

Each accepted input gets the next admission ID. A deferred input returns an empty delivery list. At capacity, another deferrable input returns `deferqueue.ErrFull` with the original snapshot and spends no ID. On exit, deliveries start with the triggering command and continue with queued commands in admission order. If replay re-enters the holding state, the remaining suffix waits for its next exit.

Serialize calls per instance. Persist `next` as one snapshot containing the control state, last admission ID, and pending commands with their payloads. Use an event type with a round-trip codec. If actions need durable delivery, enqueue them in the same transaction. On save failure, retry from the previous snapshot. IDs identify admissions within an instance. Submitting the same request again after a successful save creates a new admission.

Lean proves the queue bound, silent deferral, FIFO release, and that each admitted ID occurs exactly once across pending commands and completed deliveries. Release depends on the machine leaving the holding state. The connection proof checks arbitrary configuration payloads against the extracted connection step. The separate Go test fills the queue, rejects a third input, writes JSON to disk, and starts a fresh process that finishes the handshake and applies the original two settings. Run `go -C tests/consumer test -count=1 -run TestDeferredHandshakeRestart .`. [Lean model](Lean/LeanGoFsm/Deferral.lean) · [Connection contract](examples/connection/proof/ConnectionContract.lean) · [Go restart test](tests/consumer/deferral_test.go)

### Retire a child activation's deferred commands

Use `deferqueue.ScopedPolicy` when the caller can also handle the child's deferred commands. Supply the ordinary deferral policy and an `Activation` function. Return the same key throughout one invocation, a fresh key on re-entry, and `false` in the caller. The reconnect example persists its workflow ID and generation in the machine state. Its `ScopedSnapshot` also records which activation owns the pending queue. [Go policy](deferqueue/scoped.go)

Moving from the proof phase to the hello phase releases configuration commands to the same child in FIFO order. When cancellation exits to the caller, `Dispatch` returns the retired commands in `Disposition.Discarded` with their original IDs and payloads. It checks the activation again after each replayed command. Commit the new snapshot and any dispositions that your application needs to retain together, then execute the delivered actions.

The handshake contract accounts for each admitted ID as pending, delivered or discarded, including across modeled restore. The Go acceptance test restarts with two configurations queued, exercises both release and cancellation, re-enters the child and checks a second workflow. Run `bash tests/subchart/verify.sh`. [Lean contract](examples/subchart/proof/QueueContract.lean) · [Go restart test](tests/subchart/scoped_test.go)

## Bind asynchronous work to a state

Use `childwork` when entering a parent state starts a job whose result may arrive after cancellation. Create one session per child slot with a stable UTF-8 instance ID, and persist it alongside the parent. For a document scanner, bind it to the parent's `Scanning` state.

```go
next, intents := saved.OnTransition(before == Scanning, after == Scanning)
```

On a worker callback, pass its original key to `saved.Report(childwork.Result{Key: job.Key, Success: job.Succeeded})`. Serialize callbacks with parent transitions and commit the updated parent, session, and any durable intents together. Deliver committed intents in order with `adapter.Deliver(ctx, intent)`. The adapter calls the worker's `Start` and `Cancel` methods with the captured instance and attempt. Its `Notify` callback receives the accepted outcome. Workers and notification handlers that retry delivery can use the instance, attempt, and action as their idempotency key. For an explicit exit and re-entry of the same state, apply `Cancel` then `Begin` and retain both calls' intents in order. [Go session and transition API](childwork/session.go) · [Worker adapter](childwork/adapter.go)

A worker can call `ReportProgress` with its execution key, a strictly increasing sequence starting at one, and completed units. Persist the returned session. Progress emits no effects, keeps the attempt active and survives restore. Starting the next attempt resets its progress. Repeated and reordered messages, a foreign instance, and messages for a canceled or completed attempt leave the saved value unchanged. Snapshots from earlier versions restore with zero progress. [Fresh-process scan test](tests/consumer/scan_progress_test.go)

Restore the latest committed session before handling callbacks. An active session resumes with its existing attempt. Every new start increases the counter, and a start at the maximum `uint64` is disabled. Lean proves that only the owned attempt can succeed or fail, that exiting retires it and emits its cancellation, and that its later reports stay silent across any future input sequence. The Go consumer cancels scan 7, restores scan 8 in a fresh process, and receives one parent completion after the worker reports success for 7, 8, and 8. Run `go -C tests/consumer test -count=1 -run TestScanIgnoresRetiredResultsAfterRestart .`. [Lean proof contract](childwork/proof/ChildWorkContract.lean) · [Go restart test](tests/consumer/childwork_test.go)

## Hold a transition until an external decision

Import `github.com/franchb/lean-go-fsm/approvalhold` and use `Hold[C]` to save a proposed command of type `C` until an external decision arrives. Allocate a stable, unique numeric owner ID for each independently persisted hold, including across workflow types. A token contains both that ID and its attempt number. On restart, restore the saved hold to retain its attempt counter.

```go
type Payment struct { Cents int }
hold := approvalhold.New[Payment](orderID)
held, token, err := hold.Prepare(Payment{Cents: 750})
if err != nil { return err }
// Save held with the order and enqueue the approval request carrying token.
// Later, restore held and pass the token received from the decision maker.
next, payment, accepted := held.Approve(receivedToken)
if accepted {
    // Commit next together with the order transition and its charge for payment.Cents.
}
```

`Pending` recovers the current token. `Cancel(token)` discards the command on a match. A busy hold rejects another preparation, and an exhausted attempt counter returns `ErrExhausted`. Serialize decisions per owner and persist the updated hold with its workflow before delivering effects. Lean proves the token checks and retirement across arbitrary future inputs. The separate Go consumer exercises payload persistence and dispatch, including decisions sent to the wrong workflow with a matching attempt number. [Approval hold contract](approvalhold/proof/ApprovalHoldContract.lean) · [Two-workflow restart test](tests/consumer/approvalhold_test.go)

Use the deploy pattern when a transition must wait for an approval while the workflow stays in its source state. Promoting a staged release issues a fresh hold token and emits only `RequestApproval`. The release stays in `Staged` with the hold recorded in its data. `Release` belongs to the destination and is emitted only when an approval carrying that token commits the transition. [Deploy model](examples/deploy/source/Deploy.lean) · [Go session](examples/deploy/session.go)

```go
import (
    "github.com/franchb/lean-go-fsm/examples/deploy"
    model "github.com/franchb/lean-go-fsm/examples/deploy/machine"
)

r := runner.New(restored, deploy.Step, save) // restored is a deploy.Session read from JSON
effects, err := r.Dispatch(model.InputPromote())
// effects is [RequestApproval 1]. r.State().Held() returns 1, true.
x := r.State().Explain(model.InputRetire())
// x.Reason is Busy: competing commands are rejected while the hold is pending.
effects, err = r.Dispatch(model.InputApprove(1))
// The release is Live and effects is [Release 1].
```

Persist the session with the returned effects in the save hook. `deploy.Session` encodes the state snapshot, the last issued token and the pending flag. Restoring rejects a pending hold outside `Staged` or one without an issued token. `InputCancel(token)` keeps the source state, releases the hold and emits `Withdraw`. `ExplainInput` distinguishes a busy competing command, a decision with no pending hold, a stale token, an unavailable command and an exhausted token counter.

Lean proves that prepare keeps the source and emits only the approval request. While a hold is pending, every input other than a decision carrying its token leaves the session unchanged and emits nothing. A matching commit emits `Release` once, and approving again is rejected. Cancellation keeps the source. Committing or cancelling retires the token, so a later decision carrying it is rejected silently after any future input sequence. Restoring a saved session preserves every future result. The Go consumer holds a release, restarts in a fresh process while approval is pending, and rejects a competing retirement and promotion. It then commits once, or cancels and rejects the late approval, and inspects the persisted effects after a second restart. Another test compares the hold-and-complete sequence with looplab's `Async` leave callback and `Transition` call. Run `go -C tests/consumer test -count=1 -run 'Deployment|Looplab' .`. [Lean contract](examples/deploy/proof/DeployContract.lean) · [Go acceptance test](tests/consumer/deploy_test.go)

## Generate and verify
For application-owned state identifiers, see [generation without JSON snapshots](docs/generation-options.md).

Install the CLI with `go install github.com/franchb/lean-go-fsm/cmd/lean-go-fsm@v0.1.0-alpha.39`. Generation requires Go 1.27.4 and Lean/Lake 4.36.0. The Go module pins the extractor to release `v0.1.0-alpha.20`. The generated packages use only Go and the standard library.

```sh
lake build
go build -o /tmp/lean-go-fsm ./cmd/lean-go-fsm
/tmp/lean-go-fsm gen examples/order/source/Order.lean -o examples/order/machine
go test ./...
```

To define another machine, copy an example's `source/`, `proof/` and `proof-contract.json`. Give the DSL namespace the Lean module name. The contract selects its `stepResult` root and pairs each theorem with a separately declared expected proposition. Pass the source file and a fresh output path to `gen`. Re-running the command at an existing output verifies byte equality. To inspect a changed machine, generate into a fresh directory before replacing the previous package.

The CLI runs native extraction with required translation validation, then runs `lean-go check-proofs --require-validation ... --revalidate`. It publishes the Go package, `machine.ir.json`, `machine.validation.json`, and `proof-evidence.json` together after every check succeeds. A directory outside an existing Go module also receives a standalone `go.mod`.

## Generate a typed workflow adapter

After generation, run the optional adapter command on the machine directory. Give the adapter a separate output directory. The generated package name is `adapter`. Import it under a local alias such as `a`.

```sh
lean-go-fsm workflow examples/upload/machine -o ./uploadadapter
```

```go
api := a.Contract("part/v1")
raw, startup, err := a.Start(machine.Data{})
if err != nil { return err }
if err := store.Create(ctx, run, raw, startup...); err != nil { return err }
wire, err := api.Command(a.Command{Input: machine.InputBegin(42)})
if err != nil { return err }
if _, err := store.Admit(ctx, run, "begin", wire); err != nil { return err }
receipt, committed, err := store.ConsumeAny(ctx, api.Step)
```

Use `api.Response(receipt)` on a committed receipt and `a.Restore(raw)` on persisted snapshots. The adapter uses the generated typed explanation, keeps symbolic refusal codes and emits ordered workflow effects with a JSON `EffectPayload`. Timer actions remain external intents. Applications choose their database, schema identifier and delivery policy.

The generator expects `ExplainInput`, `Initial` or `StartEffects`, and input constructors with Boolean or fixed-width unsigned arguments. Data must contain exported scalar fields of those types. Effects require `Kind Action` and may include scalar fields and Data. Unsupported layouts fail generation. The wire format uses a JSON array beginning with the constructor name followed by positional arguments. Preserve integer widths and the original canonical encoding across retries. Choose a new schema when changing the wire contract.

See [the independent Go test](tests/consumer/workflow_adapter_test.go) and [the upload adapter model](examples/upload/proof/WorkflowAdapter.lean). The model checks dispatch and refusal semantics. The Go tests cover generated codecs, replay and restart.

## Test a Go handler against the model

Export fixtures on the machine author's build host, then run them in a consumer module with Go alone.

```sh
go run ./cmd/lean-go-fsm fixtures examples/order/source/Order.lean > tests/consumer/checkout/testdata/order.json
go -C tests/consumer test -v ./checkout
```

The versioned JSON object contains `schema` (`lean-go-fsm/fixtures/v1`), `machine`, `initial`, and `cases`. Each case is an independent sequence starting at `initial`. Each step records `source`, `event`, `target`, and an ordered array of `actions` using fully qualified constructor names. Start a fresh handler for each case. For every step send the event through the application's normal input path, then compare the resulting state and the actions observed at its output boundary.

The exporter builds a path from startup to each reachable state, extending it once for each handled event. Before publishing JSON, Lean's kernel checks that every step replays from its case's initial state and that every reachable pair with `enabled state event = true` occurs in a case. This includes explicitly handled silent self-loops. A machine with no reachable handlers exports an empty case list. The coverage claim applies to the finite control model. Use the typed exporter below to exercise payload guards and effect arguments.

The [separate Go project](tests/consumer/go.mod) runs ten exported cases through its [checkout HTTP handler](tests/consumer/checkout/handler.go) and records delivered actions. The suite checks that shipping followed by delivery emits `Confirm` before `CloseOrder`. A regression test routes `POST /pay` to cancellation and verifies that the fixture catches the wrong state and action. [Consumer tests](tests/consumer/checkout/handler_test.go)

To check refused commands too, export the complete suite.

```sh
lean-go-fsm fixtures --complete examples/order/source/Order.lean > tests/consumer/checkout/testdata/order-complete.json
go -C tests/consumer test -v ./checkout
```

Each row in `lean-go-fsm/fixtures/v2` adds an `enabled` Boolean. Use it to check the dispatch outcome even when a handled self-loop and a refusal have the same state and effects. Lean checks that every reachable state and declared event occur together as the final step of a case, that its prefix contains only handled commands, and that every row agrees with the model. The order suite covers all 30 pairs. The checkout test checks HTTP 200 on its ten handled commands, HTTP 409 on its twenty refusals, the resulting state, and the effects delivered in order.

To test what the handler does immediately after each command, export the two-command suite.

```sh
lean-go-fsm fixtures --two-commands examples/order/source/Order.lean > tests/consumer/checkout/testdata/order-two-commands.json
go -C tests/consumer test -count=1 ./checkout
```

Each case in `lean-go-fsm/fixtures/v3` uses the same row fields as v2. Its final two rows exercise an ordered pair of commands. Either can be refused. Lean checks that the setup starts at the initial state and uses only handled commands, that every row matches the model's acceptance, successor and ordered actions, and that every reachable state has a case for every ordered pair of declared events. The order export has 150 cases (6 states × 5 first commands × 5 second commands). From `Created`, the checkout handler must return HTTP 409 for `Ship`, then accept `Pay`, enter `Paid` and deliver `Charge`. [Checkout replay and mutation test](tests/consumer/checkout/handler_test.go)

### Use the Go conformance SDK

A Go team can commit a complete v2 file or an ordered-pair v3 file and import [fsmtest](fsmtest) in its tests. For [business outcomes](docs/business-outcomes.md), export v4 with `fixtures --outcomes` or `fixtures --outcomes --two-commands` and use `ParseOutcomes` and `CheckOutcomes`. For [chart executors](docs/executor.md#replay-creation-and-restore), export v5 with `fixtures --lifecycle` or `fixtures --lifecycle --two-commands` and use `ParseLifecycle` and `ReplayLifecycle`. The package uses only the standard library. Give it the expected machine, initial state and **all** declared event names, including events the handler always refuses. A missing event column, a broken setup path or an inconsistent decision then fails before the handler runs.

```go
func TestCheckout(t *testing.T) {
    data, err := os.ReadFile("testdata/order-complete.json")
    if err != nil {
        t.Fatal(err)
    }
    spec, err := fsmtest.Parse(data, "Order", "Order.State.Created",
        "Order.Event.Pay", "Order.Event.Ship", "Order.Event.Deliver",
        "Order.Event.Cancel", "Order.Event.Refund")
    if err != nil {
        t.Fatal(err)
    }
    fsmtest.Check(t, spec, httpAdapter,
        fsmtest.AllTransitions(), fsmtest.RefusedCommands(), fsmtest.ConcurrentCommands())
    fsmtest.Check(t, spec, sqliteAdapter, fsmtest.RestartAndRetry())
}
```

Each [adapter factory](tests/consumer/checkout/sdk_test.go) receives a fresh subtest. Return an `fsmtest.Adapter` whose `Send(id, event)` reports acceptance and whose `Observe()` reads the state and cumulative ordered action log. Report an ordinary refusal as `false, nil`. For retry tests, `Restart()` must reopen the same persisted instance. The runner compares observations before and after reopening, repeats the final command with its original ID and checks the decision and log again. The SQLite adapter also checks receipt identity and version.

```sh
go -C tests/consumer test -race -count=1 -run SDK ./checkout
go -C tests/consumer test -run 'TestCheckoutSDK/refused/Order.State.Created/Order.Event.Ship' ./checkout
```

For concurrent tests, two goroutines send distinct IDs after each setup. The two decisions, final state and action log must match a serial order consistent with completed calls. Order exercises 150 event pairs, 10 handled cases, 20 refusals and 30 restarts. The [Lean contract](examples/order/proof/OrderConformance.lean) covers selection and both serial lookups for a complete table, plus same-ID retry on a restored committed mailbox. The Go tests sample schedules and exercise actual storage. Use the original checked export, since the parser cannot authenticate a modified model.

For a handler that owns its transactions, see [how to test revision conflicts and crash recovery](docs/recovery.md). The examples interrupt SQLite workers before commit, during delivery and between two durable writes.

### Connect the SDK to application data

| What the handler uses | What to check |
| --- | --- |
| [Source checkpoints](docs/checkpoint.md) | Compare sink attempts, confirmations, proposed saves and the durable cursor across retries and restart. |
| [Opaque IDs and versions](docs/opaque.md) | Compare instance identity before version order. Distinguish missing values from zero when a scanner restarts or a document name is reused. |
| [TLA+ counterexamples](docs/tlc.md) | Map TLC actions to Go requests and expected observations. Mark ignored actions explicitly and locate the first mismatch in the original trace. |
| [Protobuf enums](docs/protobuf.md) | Generate typed conversions between wire numbers and fixture symbols. Check aliases, unspecified values and unknown numbers without adding Protobuf to the SDK. |

### Reuse the SDK with typed handlers

Load a v1 or explained v2 export with `fsmtest.LoadTyped(t, path, machine)` or `fsmtest.ParseTyped(data, machine)`. Connect a fresh handler per trace with `fsmtest.TypedAdapter[Input, Data, Effect]`. Use `json.RawMessage` as the input type to send the original JSON to a handler that owns its decoder. Use concrete data and effect types matching the wire representation, including decimal-string integers where required.

```go
spec := fsmtest.LoadTyped(t, "testdata/upload-reasons.json", "Upload")
fsmtest.CheckTyped(t, spec, newUploadHandler,
    fsmtest.AllTransitions(), fsmtest.RefusedCommands(),
    fsmtest.CheckReasons(), fsmtest.CheckEffects())
```

The adapter's `Send` returns acceptance and the symbolic reason. `Observe` supplies state, data and the cumulative ordered log of command effects. Exclude startup effects. Both modes check the initial snapshot and all setup steps through the last selected row. V2 always checks reasons, including the acceptance code. `CheckReasons` requires v2. `ReplayTyped` returns an error for callers outside subtests. Structural checks cannot authenticate an export. Use the original checked fixtures.

[The independent upload adapter](tests/consumer/uploadhandler/sdk_test.go) runs 16 v1 steps and 23 v2 steps covering 14 classes and seven rejection codes. [Lean checks the model observations and coverage](examples/upload/proof/TypedConformance.lean). The Go tests also inject wrong acceptance, payload and reason values.

### Race typed commands and retry after restart

```go
fsmtest.CheckTyped(t, spec, durableAdapter,
    fsmtest.RestartAndRetry(), fsmtest.ConcurrentRetries(), fsmtest.ConcurrentCommands())
```

Provide a fresh adapter per scenario. With `RestartAndRetry`, the runner reopens the same instance after each step, observes it and resends the same ID and payload. `ConcurrentRetries` races two identical calls after each prefix. Both callers must get the expected decision and the cumulative effect log must match one execution. Set `CommitCount` for durable handlers to detect extra commits even when a refusal emits no effects.

`ConcurrentCommands` races each adjacent pair of typed inputs with distinct IDs. Set `Reference` to an independent serial adapter factory. Each possible order starts from the checked prefix. The runner checks replies by caller, final state, data and ordered effects. A call that finished before the other started must come first. `Send` must be safe for concurrent use and must return errors to the runner. Call testing.T.Fatal only on the test goroutine.

[The SQLite example](tests/consumer/uploadhandler/races_test.go) uses the generated contract with a serial JSON handler for comparison. [The model contract](examples/upload/proof/TypedRaces.lean) checks the two serialized outcomes, identity conflicts and same-ID retry. Actual Go tests sample schedules.

### Test payload guards and effect arguments

```sh
lean-go-fsm fixtures --typed examples/upload/source/Upload.lean > tests/consumer/uploadhandler/testdata/upload.json
go -C tests/consumer test -v ./uploadhandler
```

Each case in `lean-go-fsm/typed-fixtures/v1` starts at the declared initial control state and data. Send each row’s `input` to the handler. Compare acceptance with `enabled`, the new snapshot with `target` and `data`, and the delivered effects with `effects` in order, including their arguments. Rejected requests are steps too. The suite lists each class and its predicted guard outcome in `classes`. Startup effects precede the first request and are outside this format.

The upload has 14 classes. One case sends part 42 on attempt 7, pauses, resumes on attempt 8, then sends stale, wrong-part, future and matching acknowledgements. Only the matching acknowledgement completes the upload and delivers `CancelTimer(42,8)` followed by `Commit(42,8)`. A second case exercises timeout and cancel at the largest `uint64` attempt. The upload wire format carries attempts as decimal strings. [Fixture plan](examples/upload/source/Upload/Fixtures.lean) · [Go handler](tests/consumer/uploadhandler/handler.go) · [Consumer tests](tests/consumer/uploadhandler/handler_test.go)

To export another typed machine `M`, add a module `M.Fixtures` under its source directory that imports `M`. Define these declarations in the `M.Fixtures` namespace.

| Declaration | Purpose |
| --- | --- |
| `Class` | A finite type of payload classes with `LeanGoFsm.Fintype`, `DecidableEq` and distinct `Repr` names. |
| `classifyCase : State → Data → Input → Class`, `accepts : Class → Bool` | Assign each request one class and give its expected guard outcome. |
| `guard_agreement s d i` | Prove `accepts (classifyCase s d i) = enabledInput s d i` for all states, data and inputs. |
| `initialData : Data`, `witnesses : List (List Input)` | Supply a starting data value and concrete request sequences that reach every declared class. |
| `DecidableEq`, `Lean.ToJson`, `Lean.FromJson` instances | Supply these for `Data`, `Input` and `Effect` using the consumer’s wire format. |

The exporter replays the concrete prefixes from `initialState` using `enabledInput`, `stepInput` and `bindEffect`. Lean’s kernel checks the recorded states, data, acceptance and ordered typed effects, and requires a reachable witness for every class. A class can represent many payload values. The universal proof covers their guard outcome. Lean checks the exact effect arguments for the concrete requests in the suite. Before writing JSON the exporter also checks the concrete values round-trip through the model’s codecs. Run `bash tests/consumer/verify-typed-fixtures.sh` to reproduce the export and the missing-witness rejection.

### Test rejection reasons

```sh
lean-go-fsm fixtures --typed --reasons examples/upload/source/Upload.lean > tests/consumer/uploadhandler/testdata/upload-reasons.json
go -C tests/consumer test -v ./uploadhandler
```

The opt-in `lean-go-fsm/typed-fixtures/v2` format adds a `reason` string to every row and lists the observable rejection codes in `reasons`. Compare `reason` with the code returned by the handler, including the model's fully qualified `None` code on accepted commands. The upload suite checks that part 42 awaiting attempt 8 distinguishes stale attempt 7, future attempt 9, and a stale acknowledgement for part 41. It also checks the matching acknowledgement and an unavailable command after completion. The consumer regression swaps the stale and future codes while preserving the handler’s acceptance, snapshot and delivered effects. [Consumer replay](tests/consumer/uploadhandler/handler_test.go)

For a machine `M` with `explainInput`, add `M.Fixtures.Reasons` under its source directory. Import `M.Fixtures` and supply these declarations in the new module’s namespace. [Upload example](examples/upload/source/Upload/Fixtures/Reasons.lean)

| Declaration | Purpose |
| --- | --- |
| `observableReasons : List RejectionReason` | List each reportable rejection code once. Its `Repr` name must distinguish it from all other codes, including `None`. |
| `reasonWitnesses : List (List Input)` | Supply traces covering each class and each declared rejection code. These may reuse the v1 `witnesses`. |
| `rejection_covered inputs i` | After replaying any input prefix from `(initialState, initialData)` with `stepInput`, show that if `enabledInput` rejects `i`, its `explainInput` reason belongs to `observableReasons`. |

The exporter builds v2 rows from the explained result. At each prefix, Lean checks the recorded reason against `explainInput`, acceptance against `enabledInput`, and the resulting state, data and ordered effects against `stepInput` and `bindEffect`. It also checks that every declared reason occurs on a reachable rejected row. The v1 command and schema remain available for consumers that check acceptance and effects.

## Review a model

Export the finite control model for an `fsm` or `specialize_fsm` declaration from its proof-contract project. The installed CLI stages the Lean sources and evaluates the model with the project’s pinned Lean toolchain.

```sh
lean-go-fsm export examples/upload/source/Upload.lean > upload.json
```

The `lean-go-fsm/table/v1` JSON contains the initial state and declared state, event and action IDs. Each transition has a source, finite event kind, target and list of actions in emission order. Rows follow the model's state and event enumeration. Explicit no-ops have a self-edge and an empty action list. Implicit defaults have no row. Typed-input guards run before finite event dispatch. Historical configurations retain their full symbolic state IDs. The initial marker identifies the starting configuration. Startup actions are outside the transition rows.

Render a Lean model directly, or render a previously exported table without invoking Lean:

```sh
lean-go-fsm graph examples/upload/source/Upload.lean > upload.dot
lean-go-fsm graph upload.json > from-table.dot
dot -Tsvg upload.dot -o upload.svg
```

The dot at the start points to the initial configuration. Each edge label shows the finite event kind followed by any actions in emission order. Parallel edges represent different handled events. DOT uses full state IDs internally and sorts nodes and edges for review.

The example graphs are checked into [order](examples/order/model.dot), [connection](examples/connection/model.dot) and [upload](examples/upload/model.dot). For upload, `Resume` from `PausedAfterSending` emits `SendPart` and returns to `SendingAfterSending`. From `PausedAfterAwaitingAck` it emits `ArmTimer` and returns to `AwaitingAckAfterAwaitingAck`. A handled `Timeout` while awaiting an acknowledgement emits `CancelTimer` followed by `SendPart`.

With Graphviz installed, run `go test -tags graphcheck -count=1 ./tests/graphs` to regenerate the three diagrams, parse their DOT, and compare every state and event with the generated Go API.

## Review changes between model versions

Save the exported JSON from each version and compare the two files in deployment order.

```sh
lean-go-fsm diff old.json new.json
```

The report uses fully qualified IDs. It lists machine and initial-state changes, inventory additions and removals, changes to the relative declaration order of shared events, and explicit handlers gained or lost. A changed handler shows its old and new target or ordered actions. Reordering rows alone produces an empty diff. Both tables must use `lean-go-fsm/table/v1`. This comparison covers finite control. Typed guards, application data and startup actions require separate review.

Use `lean-go-fsm diff --check-snapshots old.json new.json` to check the machine identity and every state ID from the old table against the new one. The command prints the same finite-control report. In this mode exit 3 means that at least one old state snapshot needs a migration. A renamed state appears as one removal and one addition. Exit 0 allows transition changes when every old state ID still restores. Exit 1 signals an input or I/O error and exit 2 signals incorrect usage. This check applies to the generated v1 state snapshot format.

The [upgrade consumer test](tests/upgrade/verify.sh) saves two paused uploads with the alpha.6 Go package. In the revised fixture, an upload paused while awaiting an acknowledgement restores successfully and resuming it now emits `SendPart`. The other paused state has a new name, so restoring its old ID returns an error. Run `bash tests/upgrade/verify.sh` to reproduce the comparison.

### Compare finite typed behavior

Use `replay.ExploreTyped(initial, inputs, limit, view, step)` in each version to build a `replay.TypedTable`. Supply comparable states containing every field that affects future behavior, a deterministic step and a finite list of distinct JSON-encodable commands. Normalize each public state label and data view across versions. Use explicit wire types for effects, including their arguments. Exceeding the positive state limit returns an error.

Save both tables as JSON for the CLI comparison.

```sh
lean-go-fsm diff --typed old.json new.json
```

The CLI and `replay.DiffTyped` compare the initial views and then search paired reachable states in breadth-first order. The report includes `found`, the shortest input sequence and both observations at the difference. Ties follow the old input order. Refusals, reasons and ordered effect arguments count. Numbers keep their exact JSON spellings and object key order is immaterial. A valid comparison exits 0 whether a difference exists or not.

A `lean-go-fsm/typed-table/v1` table lists inputs, an initial ID and states with local IDs, public labels, data and one step per input in order. Every step needs a target, enabled flag, reason string and effects array. The input sets must agree and all targets must exist. A negative result applies only to these finite models and this alphabet. Compare startup effects separately.

[The upload example](tests/consumer/typed_diff_test.go) detects changes to an acknowledgement reason and a commit argument. [Lean checks the distance certificate rules](examples/approval/proof/TypedDifference.lean) for minimality and agreement. Go builds and checks the search frontier and replays the witness.

### Find a shortest behavior change

```sh
lean-go-fsm diff --witness --renames upload-renames.json old.json new.json
lean-go-fsm diff --witness --from Upload.State.PausedAfterAwaitingAck --renames upload-renames.json old.json new.json
```

`--witness` prints JSON for replay. It starts at the two initial states, or at the supplied old state ID and its counterpart after applying any `--renames` map. It compares the next state under that map, the ordered action list, and `Enabled`. An omitted handler stays put and emits nothing with `enabled: false`. An explicit no-op reports `enabled: true`.

The report records both original start IDs and the shared event IDs in old declaration order. When `found` is true, `events` is a shortest distinguishing sequence, with ties broken by that event order. For a nonempty sequence, `old` and `new` give the final event's enabled flag, resulting state ID and actions as each package reports them. If the initial states already differ after applying renames, the sequence is empty. When `found` is false, every sequence over the shared event IDs agrees from the selected start on these three observations. Use the structural diff for added or removed events and declaration order. Typed payload guards, startup effects and persistence are outside this comparison.

A valid report exits 0 whether a witness is found or not. Combining `--witness` with `--check-snapshots` retains the snapshot check's exit status. An unknown or unmapped saved start gives an input error.

The [upgrade replay test](tests/upgrade/testdata/witness_test.go) follows the reported events through two generated Go packages. Starting from the saved pause, `Resume` produces `ArmTimer` with the old package and `SendPart` with the revised one. Run `bash tests/upgrade/verify.sh` to check the source build, or pass the path to an installed CLI as its argument.

### Review an explicit state rename

Supply a JSON array of pairs such as `[["Connection.State.Connecting","Connection.State.Dialing"]]`. Each removed source ID must appear once and point to a distinct newly added state in the same machine.

```sh
lean-go-fsm diff --check-snapshots --renames renames.json old.json new.json
```

The report lists the declared renames and compares handlers and destinations using the new IDs. Independent behavior changes still appear. An invalid or incomplete map exits 1. Exit 0 with a map means old state IDs are covered **after applying that map**. The default check still reports snapshots requiring migration with exit 3.

### Apply a rename in Go

Build a plan once from the same exported JSON and rename file used in CI. Pass it the JSON produced by the generated state's `MarshalJSON`. For a larger application record, decode its control field as `json.RawMessage` and pass just that field.

```go
plan, err := migration.New(oldExport, newExport, renameJSON)
if err != nil {
	return err
}
control, err := plan.Migrate(savedControl)
if err != nil {
	return err
}
return json.Unmarshal(control, &restoredState)
```

Import `github.com/franchb/lean-go-fsm/migration`. The helper changes only the state string and returns a separate byte slice. Reapplying the plan preserves the bytes. Unknown IDs, foreign machines and unsupported snapshot versions return an error. Retire old writers before persisting new IDs. The application owns persistence and any changes to data, deadlines or queued effects.

The [upgrade test](tests/upgrade/verify.sh) uses this same Go helper for a multipart upload and a flat connection protocol. A migrated upload retains part 42 and attempt 9, then emits one `SendPart` on resume. A saved `Connecting` connection restores as `Dialing`, then reaches `Open` and emits one `Open` on `Ready`. Run `bash tests/upgrade/verify.sh` from the checkout to reproduce both upgrades.

### Replay concrete typed inputs

Two versions can export identical finite tables and disagree on a particular payload. Use the Go `replay` package when changing guards, application data updates, or typed dispatch. Supply two adapters, one saved snapshot, and a sequence of application inputs. Each adapter restores its version, calls its generated `EnabledInput` and `StepInput`, and maps its results to shared state and action IDs and a common data view.

```go
difference, err := replay.Compare(snapshot, commands, oldAdapter, newAdapter, equalData)
if err != nil {
    return err // restore failed or the starting state or data differs
}
if difference != nil {
    log.Printf("input %d (%v): old %+v, new %+v",
        difference.Index, difference.Input, difference.Old, difference.New)
}
```

The first difference includes availability before dispatch and the state, data, and ordered actions after dispatch. On agreement, both return values are nil. That result covers the supplied snapshot, inputs, and data comparison. Use `diff --witness` for an exhaustive comparison over shared finite event kinds from a selected start.

The upload upgrade fixture changes the accepted part range to 1–10,000. The finite tables are identical. Typed replay detects divergence at 0 and 10,001 and agreement at 1 and 10,000. From a waiting snapshot, both versions ignore a stale acknowledgement, then emit `CancelTimer` followed by `Commit` for the matching one. Run `bash tests/upgrade/typed.sh` to reproduce the comparison. [Go adapters and assertions](tests/upgrade/testdata/typed_test.go)

For models emitting typed effects, use `replay.CompareEffects` with an `EffectAdapter` for each version. Supply equality functions for both the normalized data and the effects. Compare each effect’s kind and captured arguments in emission order. In the [timer upgrade test](tests/upgrade/testdata/effects_test.go), both packages enter the same state with attempt 7 and emit `ArmTimer`. Comparing arguments reveals that the candidate armed attempt 0. Run `bash tests/upgrade/typed.sh --effects` to check both examples.

For handlers that expose rejection codes, use `replay.CompareExplained`. Each adapter calls its version's `ExplainInput`, maps its reason constructors to stable public IDs, and returns the successor session and ordered effects. A difference reports the first input index and both public observations. Run `bash tests/upgrade/reasons.sh` to compare independently generated upload machines. The same saved attempt accepts a constructor rename that maps to `stale-ack` and detects a change from `stale-ack` to `future-ack`.

`LeanGoFsm.Migration.Explained.Contract` extends the ordinary migration contract with equality of those IDs on related sessions. Its `after_restore` theorem covers every finite continuation, including silent refusals. The `toContract` projection gives the ordinary contract and `erase_run` recovers its per-input observation trace. [Lean contract](Lean/LeanGoFsm/Migration.lean)

### Prove compatibility after a typed snapshot migration

Use `LeanGoFsm.Migration.Contract` when a deployment changes how it stores a session. Define a relation over both versions’ control state and data. Prove that migrating a valid old snapshot establishes the relation and that one shared typed input preserves it, including handler availability and the ordered list of effects with all arguments. The library then proves agreement for every finite input stream. [Reusable Lean contract](Lean/LeanGoFsm/Migration.lean)

The upload example splits a 64-bit attempt ID into two JSON-safe 32-bit words. Its proof compares both versions’ upload logic, including the released guards and timer argument binder. Go tests restore a waiting upload written by v0.1.0-alpha.22 and exercise both codecs. Run `bash tests/upgrade/typed-migration.sh` to replay the acknowledgements and see generation reject a changed timer ID even with identical finite tables. [Go migration example](examples/upload/README.md#upgrade-a-saved-upload) · [Upload proof](examples/upload/proof/UploadMigrationProofs.lean)

## Examples

| Example | Kernel-checked claims |
| --- | --- |
| [Order](examples/order/proof/OrderProofs.lean) | `no_shipped_without_paid`, `refund_only_after_charge`, `cancel_terminal_in_two`, `bounded_terminal`, `step_total`, `mailbox_is_serial`, `mailbox_closes_on_terminal`, `cancel_closes_mailbox`, `failed_cancel_stays_open` |
| [Resumable upload](examples/upload/README.md) | `flat_trace_agreement`, `startup_agreement`, `stale_timeout_ignored`, `wrong_ack_ignored`, `resume_rearms_pending_part`, `typed_step_refines_policy`, `enabled_input_iff_handler_selected`, `in_state_iff_active_path`, `cancel_from_every_live_phase`, `effect_trace_erases_to_actions`, `pause_resume_timer_arguments`, `stale_timeout_emits_no_effects`, `resume_saved_grandchild`, `typed_fixture_partition` |
| [Rollout readiness](examples/rollout/proof/RolloutProofs.lean) | `initial_pair`, `specialized_run_agrees`, `containers_run_independently`, `target_runs_independently`, `ready_iff_both`, `base_run_agrees`, `readiness_changes_exact`, `step_actions_in_order`, `whole_observation_step`, `selected_exits_disjoint`, `next_configuration_legal`, `traversal_independent`, `abort_suppresses_promotion`, `review_enables_both` |
| [Connection](examples/connection/proof/ConnectionProofs.lean) | `no_double_open`, `close_always_reachable`, `close_in_two`, `flat_trace_agreement`, `restart_keeps_socket`, `deferred_ids_accounted`, `deferred_replay_fifo`, `handshake_releases_in_order` |
| [Checkout validation](examples/checkout/proof/CheckoutProofs.lean) | `startup_agreement`, `macrostep_agreement`, `audit_before_cancel` |
| [State-owned child work](childwork/proof/ChildWorkProofs.lean) | `fresh_entry`, `owned_report`, `cancel_exit`, `exit_retires`, `retired_reports_silent` |
| [Held deployment](examples/deploy/proof/DeployProofs.lean) | `prepare_holds_source`, `held_until_decision`, `commit_once`, `cancel_keeps_source`, `decided_token_retired`, `stale_token_silent`, `explanation_erases`, `restore_preserves` |

The order proof requires a visit to Paid before reaching Shipped. In the connection model the Open action occurs at most once over the entire trace. A handshake retry from either connected leaf resets the handshake and arms its timer while retaining the socket. Two Cancel events from any reachable order state suffice to reach Delivered or Cancelled. Two Close events from any reachable connection state suffice to reach Closed. These event-specific claims are stronger than the existential bounded-reach checks.

## What is and is not guaranteed

Lean proves the source `step` semantics and the properties named in each proof contract. The checker binds those theorems to the source and generated bytes. Translation validation proves that returning IR executions agree with the source and checks return witnesses on sampled root inputs. The Lean transition is total by construction.

The pinned extractor accepts a monomorphic result record containing a concrete recursive action list. The Lean `step` projects its state and decodes its actions in order. The generated Go facade exposes `Step(State, Event) (State, []Action)`. The Go emitter, facade and Go compiler are in the trusted or tested part of the path. CI compares every flat order, connection, and rollout state/event pair with independently evaluated Lean results. The upload oracle executes the hierarchical Lean interpreter. CI fuzzes Go event sequences for ten seconds per example.

Go tests exercise the hand-written runner, migration and replay helpers, snapshot restore and durable upload. The application owns event serialization, database atomicity, timer delivery, and external side effects. Those behaviors are outside the Lean proofs.

## Ragel or lean-go-fsm?

Ragel can recognize wire formats and drive event-based workflows. With lean-go-fsm, you can state a rule separately from the transition table and have Lean recheck it whenever the table changes. In the order example, every `Refund` action in a run from the initial state must have an earlier `Charge`. A Go service can also use Ragel to decode messages and pass typed events to lean-go-fsm. [Ragel vs lean-go-fsm](docs/ragel-vs-lean-go-fsm.md) walks through this choice and the cost of maintaining the proofs.

### Run the checkout reference service

[Start a checkout service](examples/checkout/service/README.md) with SQLite or PostgreSQL, durable HTTP receipts, queue metrics and an independent processor simulator. The recovery drill kills the worker after charge and refund and checks the stable retry keys. See the [shared store and typed replies](workflow/README.md), [upgrade report](migration/README.md), [typed workflow links](workflowmsg/README.md) and [eventual progress checks](temporal/README.md).
