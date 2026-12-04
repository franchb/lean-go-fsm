# lean-go-fsm

Use a verified workflow or protocol state machine in a Go application. Write one transition table in Lean, prove properties about every event stream, and call the extracted package from Go. The application supplies events and executes the returned actions in order.

```go
import order "github.com/franchb/lean-go-fsm/examples/order/machine"

state, actions := order.Step(order.Initial(), order.EventPay())
// state is Paid. The single returned action is Charge.
```

See the [roadmap](ROADMAP.md) for Go persistence, hierarchical machines, typed events, and the resumable upload example.

## Ragel or lean-go-fsm?

Ragel can recognize wire formats and drive event-based workflows. With lean-go-fsm, you can state a rule separately from the transition table and have Lean recheck it whenever the table changes. In the order example, every `Refund` action in a run from the initial state must have an earlier `Charge`. A Go service can also use Ragel to decode messages and pass typed events to lean-go-fsm. [Ragel vs lean-go-fsm](docs/ragel-vs-lean-go-fsm.md) walks through this choice and the cost of maintaining the proofs.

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

Select the additional `initialState` and `enabled` roots in the proof contract to generate `Initial()` and `Enabled(state, event)`. All three examples enable them. An explicit rule that stays in place counts as enabled, and an implicit default does not. Existing single-root contracts continue to generate `Step`.

Select the `inState` root for `InState(state, node)`. A flat machine has a node for each state. A hierarchy can expose its ancestors and leaves by supplying `chart.nodePaths` when specializing the machine. For example, `InState(s, upload.NodeTransfer())` is true while sending or waiting for an acknowledgement and false while paused.

Select the `enabledEvents` root to generate `EnabledEvents(state) []Event`. It lists each explicitly handled event kind once, in model declaration order, including inherited handlers. An empty list means the state handles no events. A particular payload can still fail its guard.

For a typed model, define `enabledInput state data input := enabled state (classify data input)` and select the `enabledInput` root. Go callers can then use `EnabledInput(state, data, input)` before dispatch. The upload model proves this query agrees with the innermost handler selected for every state, payload and data value.

The core library defines inductive reachability, event runs, and ordered action traces. It decides four propositions with finite enumeration and kernel reduction (`by decide +kernel`).

| Proposition | Meaning |
| --- | --- |
| `never_reaches bad` | Every reachable state has `bad = false`. |
| `transition_forbidden s e` | If `s` is reachable, event `e` leaves it unchanged and emits nothing. |
| `precedes a b` | Every emission of `b` has a strictly earlier `a`, including earlier positions in the same transition. |
| `bounded_reach target n` | From every reachable state, at least one event sequence of length at most `n` reaches the target. The empty sequence is allowed. |

## Generate and verify

Generation requires Go 1.27.4 and Lean/Lake 4.36.0. The Go module pins the extractor to release `v0.1.0-alpha.19`. The generated packages use only Go and the standard library.

```sh
lake build
go build -o /tmp/lean-go-fsm ./cmd/lean-go-fsm
/tmp/lean-go-fsm gen examples/order/source/Order.lean -o examples/order/machine
go test ./...
```

To define another machine, copy an example's `source/`, `proof/` and `proof-contract.json`. Give the DSL namespace the Lean module name. The contract selects its `stepResult` root and pairs each theorem with a separately declared expected proposition. Pass the source file and a fresh output path to `gen`. Re-running the command at an existing output verifies byte equality. To inspect a changed machine, generate into a fresh directory before replacing the previous package.

The CLI runs native extraction with required translation validation, then runs `lean-go check-proofs --require-validation ... --revalidate`. It publishes the Go package, `machine.ir.json`, `machine.validation.json`, and `proof-evidence.json` together after every check succeeds. A directory outside an existing Go module also receives a standalone `go.mod`.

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

## Independent machines

`left.product right` composes two flat Lean machines. Its state is a pair. A `Sum.inl` event updates the left component and a `Sum.inr` event updates the right. Actions carry the same side tag and retain their emission order. From any starting pair, `Machine.product_runFrom_left` and `Machine.product_runFrom_right` prove that each projected state and action trace equals the standalone run on that component’s events.

To extract the pair, import `LeanGoFsm.ProductTable`, build a table with `left.productTable right`, and pass it to `specialize_fsm`. Supply a handler predicate for each component and prove its disabled events stay put and emit nothing. Choose distinct symbolic names for pair states, routed events and routed actions. The generated package uses the ordinary `Step` API and saves one pair-state ID in the v1 snapshot. The table enumerates the Cartesian product of the component states. The flat components start at their declared initial states with an empty action list. [Lean example](tests/Product.lean)

The [rollout example](examples/rollout/README.md) uses one product snapshot to track a pod’s container readiness and load-balancer target health. Go callers can inspect `InState(state, NodeBothReady())` and act on `BecameReady` or `LostReady` when that result changes. Restoring a ready snapshot and replaying the last healthy observation emits nothing. A subsequent loss and recovery emits both readiness actions in order.

### Apply one observation to both components

Use `left.syncProduct right toLeft toRight` when one input supplies an event to each machine. Both projections read the same input. The returned pair contains both results, and the action list contains the left actions in order followed by the right actions in order. Applying `onChange` to this machine evaluates a predicate across the complete step. The two `syncProduct_runFrom` projection theorems cover every starting pair and input stream. For extraction, pass `syncProductHandlers` to `toFlatTable`. An observation is enabled when either component has an explicit handler. [Lean product API](Lean/LeanGoFsm/Product.lean)

## Emit actions on predicate changes

Use `m.onChange p` when a caller needs to act on a Boolean condition entering or leaving the true state. Each step emits the original actions in order, then `PredicateChange.becameTrue` or `PredicateChange.becameFalse` if the condition changed. The state already contains everything needed to compute the next crossing after restore.

To generate a Go package, specialize `(m.onChange p).toFlatTable (handlers.onChange p) stateName eventName actionName`. Supply public names for the base and crossing actions. The Lean run theorems recover the original state and ordered actions and identify every crossing from the supplied starting state. [Predicate-change proofs](Lean/LeanGoFsm/OnChange.lean)

## Hierarchical machines

Define a statechart in Lean and compile it to a flat transition table. The [statechart semantics](docs/statecharts.md) specify entry and exit order, shallow history, and the trace preservation theorems.

## Typed inputs and guards

An `InputPolicy` classifies a typed input using the current application data and updates that data after each event. Its total Lean functions cover every payload. `Machine.classified_trace` proves that the finite control model preserves the final control state and ordered actions for every typed input stream. Keep the membership checks in Lean so extraction includes them.

For Go extraction, define concrete `Input` and `Data` types and select a monomorphic `stepInput` root returning a record with `state`, `data`, and `actions`. The generated `StepInput(state, data, input)` returns the three updated values. Persist both the control state and application data together.

## Persist a state

Pass the public state directly to `encoding/json`. Its snapshot records a schema version, machine name, and fully qualified Lean state constructor. Restore with `json.Unmarshal(data, &state)`, check the returned error, then pass the restored state to the runner. Reordering constructors preserves existing snapshots. Renaming a constructor or machine requires an application migration. Older `{}` encodings lack a state identifier and are rejected.

For a service that also needs to recover pending effects, the [SQLite upload example](examples/upload/durable/README.md) saves the snapshot and its actions atomically, retries deliveries with stable IDs, and recovers overdue acknowledgement timers after restart.

## Examples

| Example | Kernel-checked claims |
| --- | --- |
| [Order](examples/order/proof/OrderProofs.lean) | `no_shipped_without_paid`, `refund_only_after_charge`, `cancel_terminal_in_two`, `bounded_terminal`, `step_total` |
| [Resumable upload](examples/upload/README.md) | `flat_trace_agreement`, `startup_agreement`, `stale_timeout_ignored`, `wrong_ack_ignored`, `resume_rearms_pending_part`, `typed_step_refines_policy`, `enabled_input_iff_handler_selected`, `in_state_iff_active_path`, `cancel_from_every_live_phase` |
| [Rollout readiness](examples/rollout/proof/RolloutProofs.lean) | `initial_pair`, `specialized_run_agrees`, `containers_run_independently`, `target_runs_independently`, `ready_iff_both`, `base_run_agrees`, `readiness_changes_exact`, `step_actions_in_order`, `whole_observation_step` |
| [Connection](examples/connection/proof/ConnectionProofs.lean) | `no_double_open`, `close_always_reachable`, `close_in_two` |

The order proof requires a visit to Paid before reaching Shipped. In the connection model the Open action occurs at most once over the entire trace. Two Cancel events from any reachable order state suffice to reach Delivered or Cancelled. Two Close events from any reachable connection state suffice to reach Closed. These event-specific claims are stronger than the existential bounded-reach checks.

## What is and is not guaranteed

Lean proves the source `step` semantics and the properties named in each proof contract. The checker binds those theorems to the source and generated bytes. Translation validation proves that returning IR executions agree with the source and checks return witnesses on sampled root inputs. The Lean transition is total by construction.

The pinned extractor accepts a monomorphic result record containing a concrete recursive action list. The Lean `step` projects its state and decodes its actions in order. The generated Go facade exposes `Step(State, Event) (State, []Action)`. The Go emitter, facade and Go compiler are in the trusted or tested part of the path. CI compares the public API to independently evaluated Lean results for every state/event pair in the flat order and connection examples. The upload oracle executes the hierarchical Lean interpreter. CI fuzzes Go event sequences for ten seconds per example.

The hand-written [runner](runner/runner.go), timers, persistence, action execution and concurrency are outside the proofs. The caller serializes event delivery. A persistence hook receives the proposed transition before the in-memory state advances. A save error returns no actions and keeps the previous state. Durable atomicity, retries after a crash and delivery of external effects belong to the application.
