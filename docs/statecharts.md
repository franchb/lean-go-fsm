# Hierarchical transition semantics

A `LeanGoFsm.Statechart` has one active leaf. The `path` of a leaf lists its ancestors and the leaf itself in outermost-first order. `initialLeaf` gives the leaf reached by following the initial child of each composite. Prove `chart.WellFormed` to check that paths agree on ancestry, default descent is consistent, and remembered composites have independent slots. The [executable cases](../tests/Statechart.lean) include a three-level tree.

- **Start.** Enter the declared initial leaf's path from the outside in, emitting each entry action in order. An application restoring a configuration resumes with its saved leaf and history. Calling `start` would produce fresh entry actions.
- **Resolution.** Offer the external event to the exact handlers from leaf to root. If every exact handler declines, search the optional wildcard handlers in the same order. With no handler, keep the entire configuration and emit nothing. A `stay` handler may emit actions and consumes the event.
- **External transitions.** Retain the common strict ancestors of the declaring source and target node. Exit the old suffix from leaf to parent, emit the transition's actions, then enter the new suffix from parent to leaf. Siblings retain their common parent. An external self-transition exits and re-enters the declaring node.
- **Internal transitions.** Use `.internal target actions` on a composite to enter a proper descendant while retaining the composite and its ancestors. The current descendants exit from the inside out, the transition actions run, and the target's path enters from the outside in, including its default children. Exited composites record history. The retained source keeps its own history slot. A self-target or a target outside the declaring source follows the external transition rules. Internal transitions take a direct node target. [Interpreter and retention theorem](../Lean/LeanGoFsm/Statechart.lean)
- **History.** A composite with a slot records its history when it exits. The default depth, `.shallow`, saves the active direct child. A `.deep` slot saves the active leaf node. A `.history composite` destination follows initial descent from the saved node. An empty slot selects the owner's optional `historyDefault` leaf, or its ordinary initial leaf when the default is omitted. A transition that exits and re-enters the same composite reads the history it just recorded.
- **Flattening.** `chart.flatten` builds a finite table indexed by the active leaf, all history slots, and the event. `flatten_step`, `flatten_runFrom`, and `flatten_trace` prove agreement with the interpreter, including ordered entry and exit actions. Table size grows with the number of independently remembered composites.

`Statechart.step` takes at most one transition per external event. Its single-leaf hierarchy shares innermost-first dispatch, internal descendant transitions, and direct-child history with SCXML. Timer delivery, storage, and execution of emitted actions belong to the Go application. [SCXML transition semantics](https://www.w3.org/TR/scxml/#transition)

For an observation shared by parallel regions, `LeanGoFsm.Regions.resolve` takes each candidate’s exit set, a list of transition IDs in priority order, and the IDs enabled in the pre-step configuration. Declare each transition once in the priority list. The result contains the winners in priority order. The chart then applies them and publishes their actions in its declared action order. The rollout exits both active leaves before their common parent on abort. [Rollout example](../examples/rollout/README.md#resolve-an-abort-and-promotion-in-one-observation)

The connection model declares `RestartHandshake` once on `Connected`. From `Open`, the generated Go step emits `ResetHandshake, ArmHandshakeTimer`. From `Handshaking`, it first emits `CancelHandshakeTimer`. Both paths end in `Handshaking` with the same socket. The Go test restores a JSON control snapshot while the application still owns its transport. [Connection chart](../examples/connection/source/ConnectionChart.lean) · [Go consumer](../tests/consumer/handshake_test.go)

## Handle unexpected external events

Set `wildcard := some fun node event => ...` on a statechart. Return `none` when the guard declines and `some rule` to take the transition at that node. The event belongs to the chart’s declared input type. Completion notifications, automatic steps and internally raised deliveries use their own exact handlers. [Protocol chart](../examples/wildcard/source/ProtocolChart.lean)

In the protocol chart, the active path is `Session/Open`. The child can quarantine unexpected commands and the parent can route them to audit. The parent’s named `Cancel` takes priority over the child’s wildcard. A failed guard on the parent’s `Guarded` command lets the child quarantine it. `Other` satisfies both wildcards and selects the child. `Outer` satisfies only the parent’s wildcard and enters `Audit`. A named `Ping` accepts with a silent stay while `Unknown` is refused. Go’s `Enabled` distinguishes the last two cases. [Stateforward comparison](../tests/initialedges/wildcard_test.go)

The proof contract establishes nearest-owner selection within each pass, exact precedence, complete refusal, and preservation of exact-only traces for charts that omit `wildcard`. For the specialized protocol it establishes agreement on acceptance, startup, final state and ordered lifecycle actions across every finite input sequence. Run `bash tests/initialedges/verify.sh` to generate the package, check its proof contract, and compare dispatches with Stateforward v1.4.1. [Expected statements](../examples/wildcard/proof/ProtocolContract.lean)

## Attach actions to an initial-child transition

Use `LeanGoFsm.InitialEdges` to attach a list of actions to each selected initial child. Give the wrapper an `initialTarget` for fresh startup. For each node, `path_eq` checks that the declared child begins the remainder of the chart’s default path. Every step down that path decreases its length, so the walk ends at a leaf. Pass `defaults.table wellFormed stateName eventName actionName` to `specialize_fsm`. Include `startResult` among the extraction roots to expose fresh entry through Go’s `Start`. [Initial-edge interpreter](../Lean/LeanGoFsm/InitialEdges.lean) · [Job chart](../examples/initialedges/source/JobChart.lean)

The job chart starts by entering `Job`. A worker that has exited to `Idle` can return to `Review` through any of three targets.

| Target | Ordered actions |
| --- | --- |
| `Job` | EnterJob, Allocate, EnterInner, Prepare, EnterReview |
| `Inner` | EnterJob, EnterInner, Prepare, EnterReview |
| `Review` | EnterJob, EnterInner, EnterReview |

Direct external and internal transitions use the declared target to determine which initial edges they traverse. History targets retain the chart’s history-entry semantics. To resume work, decode the saved state and pass it to `Step`. Fresh startup would run the initial edge actions again.

The proof contract checks the order of the complete default walk and agreement with ordinary chart traces when edge actions are empty. For any well-formed initial-edge chart with unique state and event names, its specialized table records the startup actions and exactly one row for each reachable handled pair. Looking up those rows with the default stay reconstructs the final state and ordered actions for every finite continuation. The contract also checks the concrete Lean roots used to generate the job package. Run `bash tests/initialedges/verify.sh` to compare the generated Go machine with Stateforward v1.4.1 and resume a saved review state. [Job proof contract](../examples/initialedges/proof/JobContract.lean) · [Go comparison](../tests/initialedges/job_test.go)

## Give cold resume a different entry from direct start

Declare a history default on the slot owner. The second component proves the owner occurs on the selected leaf's path. An outside leaf fails during generation.

```lean
historyDefault | .Transfer => some ⟨.Inspect, by decide⟩ | _ => none
```

The transfer example begins in `Paused`. A `Start` command enters `Sending`, while a `Resume` command with empty history enters `Inspect`. After a pause, shallow history restores the direct child and follows its initial path to `Sending`. Deep history restores `AwaitingAck` and arms its timer. The proof contract checks the full ordered action trace of both specialized tables for every event sequence. Run `bash tests/historyentry/verify.sh` to generate the deep chart, compare the entry actions across a Go JSON snapshot round trip, and check that an invalid default fails generation. [Transfer chart](../examples/historyentry/source/TransferChart.lean) · [Proof contract](../examples/historyentry/proof/TransferContract.lean) · [Go consumer](../tests/historyentry/transfer_test.go)

## Resume a nested state with deep history

Assign a slot to the composite and select its depth. The upload has one slot, owned by `Transfer`. The same transition syntax works for either depth.

```lean
slot | .Transfer => some 0 | _ => none
historyDepth _ := .deep
handle
  | .Paused, .Resume => some (.external (.history .Transfer) [])
  -- other handlers
```

Under `Transfer / Part`, `Sending` sends a part on entry and `AwaitingAck` arms its timer. Deep history restores the saved leaf and enters its path from the outside in. The stored configuration distinguishes the two paused snapshots even when the part and attempt are identical. [Upload chart](../examples/upload/source/UploadChart.lean) · [Go round-trip test](../tests/consumer/upload_test.go)

| Depth of the Transfer slot | Reachable configurations | Handled state/event pairs | Resume after pausing in AwaitingAck |
| --- | ---: | ---: | --- |
| Shallow | 9 | 18 | Enter Sending and emit SendPart |
| Deep | 13 | 27 | Enter AwaitingAck and emit ArmTimer |

Run `lake env lean --run tests/UploadHistory.lean` to reproduce the counts. Both measurements use the same nested chart and differ only in the slot depth. In charts with multiple slots, `historyDepth` can select a depth for each slot index. [Measurement](../tests/UploadHistory.lean)

Lean proves that exit records the leaf node in a deep slot, that a history target restores the leaf identified by that node, and that an empty slot selects the configured fallback or the ordinary initial leaf. Upload omits the fallback. The flattening theorem includes history in its configuration for every subsequent event sequence. The upload contract binds this correspondence to the generated table and checks the exact resume actions for both grandchildren. [Interpreter and theorems](../Lean/LeanGoFsm/Statechart.lean) · [Upload proof contract](../examples/upload/proof/UploadContract.lean)

## Settle a final child and automatic transitions

A Go `gotable.Chart` can settle startup and each public command before returning. In the [Go checkout declaration](../tests/go-completion/cmd/main.go), the ordinary payment handler targets `validationDone`. The following fields declare the rest of that command and the automatic move on startup.

```go
Final: []string{"validationDone"},
Done: []gotable.Automatic[string, string]{
    {Source: "validating", Target: "approved", Actions: []string{"approveOrder"}},
},
Always: []gotable.Automatic[string, string]{
    {Source: "initializing", Target: "validating"},
    {Source: "approved", Target: "readyToCharge"},
},
```

List only child leaves in `Final`. A `Done` source must directly own a final child. Each node can have one rule of each kind. Automatic rules use direct targets, including ordinary descent, or set `Internal` to keep the source while entering a proper descendant. A targetless `Done` with `Stay` consumes the notification once. An unconditional `Always` stay would run forever. Exits record history as usual, and public handlers can use `Resume`. The Go declarations apply to a standalone single-path chart and can use its executor.

`Flatten` ranks every leaf twice, with and without a pending completion. Automatic rule selection and destinations are independent of saved history, so these ranks cover all memories. Even a cycle outside the reachable public states fails with its closed path, for example `automatic cycle: review -> approve -> review`. Only settled results count toward `Limit`. The generated proof contract checks the rank against the Lean interpreter, uniqueness of the settled configuration and action list, and agreement for every finite input sequence. Run `bash tests/go-completion/verify.sh` to build the package and test the Go checkout, including its transaction and external plan.

Use a `CompletionChart` when one Go command should run a sequence of transitions before returning. Define the underlying chart over `Trigger Event`, wrap external events in `.input`, and mark final leaves with `isFinal`. Both startup and external dispatch settle according to the same priority.

1. Entering a final leaf raises one `.done` notification for its immediate parent, if it has one. Consume it once, including when that parent has no handler. A targetless handler can emit actions and consume the notification. Re-entering a final child raises a new notification.
2. With no completion pending, select the innermost active `.always` handler. Apply each selected rule in the ordinary exit, transition, and entry order. Repeat until the chart has no pending completion or enabled automatic rule.

Supply `workflow.table wellFormed rank decreasing stateName eventName actionName`. Lean checks that every internal step strictly decreases the natural-number rank of the configuration, including its history and pending notification. A pair of unconditional rules that lead back to the same internal configuration cannot satisfy this obligation. The settling theorem gives one stable result and one ordered action trace. Specialization exposes only reachable stable configurations and external events to Go. [Interpreter and proofs](../Lean/LeanGoFsm/Completion.lean) · [Cycle rejection test](../tests/consumer/verify-completion-cycle.sh)

In the checkout model, `Step(state, EventPaymentVerified())` from `CheckingPayment` enters the final validation child, completes `Validating`, and follows an automatic transition to `ReadyToCharge`. Go receives the actions `RecordPayment`, `MarkValidated`, `CloseValidation`, `ApproveOrder`, and `NotifyReady` in that order. The separate Go module exercises this call after a JSON round trip. Run it with `go -C tests/consumer test -v -run TestCheckoutSettlesBeforeReturning .`. [Chart](../examples/checkout/source/CheckoutChart.lean) · [Proof contract](../examples/checkout/proof/CheckoutContract.lean) · [Go test](../tests/consumer/completion_test.go)

## Raise internal events in one dispatch

Define the underlying completion chart over `Trigger (Sum Input InternalEvent)` and `Instruction InternalEvent Effect`. Public commands use `.input (.inl command)` and internal handlers use `.input (.inr event)`. In entry, exit, or transition actions, `.emit effect` adds to the public action list and `.raise event` adds to the internal FIFO.

Startup and each external command first settle pending parent completion and then enabled automatic rules. Take the oldest raised event only after those rules have settled. Handle that event on the current active path, settle again, and append any new raises behind the remaining queue. An unhandled event consumes one queue entry. The public step returns when the chart is stable and the queue is empty.

Wrap the completion chart and its termination proof in a `RaisedChart`. Its `table` also takes a natural-number rank over the configuration and pending queue. Each pop, including the work it creates, must strictly decrease that rank. Checkout gives A a cost of two and B and C a cost of one. Handling A can append C, so the queue loses one unit of work. A handler that continually requeues C fails verification. [Checkout chart and ranks](../examples/checkout/source/CheckoutChart.lean)

Lean proves that the list of delivered internal events equals the initial queue followed by everything raised during delivery. It also proves that the stable public state and ordered effects agree with the reference execution. The Go table exposes only public commands, states and effects. Run `go -C tests/consumer test -count=1 -run '^TestCheckoutDrainsRaisedEventsBeforeQueuedCancel$' .` to queue a cancel while verification is in progress and check both receipts. [FIFO interpreter and proofs](../Lean/LeanGoFsm/Raised.lean) · [Go acceptance test](../tests/consumer/completion_test.go)

## Reuse a child through named ports

Wrap a `Statechart` in a `Subchart`. Map each entry port to a live leaf with `entryLeaf`, and map terminal leaves to named outcomes with `exitPort`. For each call site, define a `Caller.continuation` from every outcome to a parent destination and its actions. Provisioning and reconnect share the handshake definition and bind its outcomes differently. [Handshake and caller definitions](../examples/subchart/source/Handshake.lean)

| Site | Entry through `fresh` | Entry through `resume` | On success | On failure | On owner cancel |
| --- | --- | --- | --- | --- | --- |
| Provision | Hello | Proof | Register device → Provisioned | Quarantine → Denied | Discard enrollment → ProvisionCancelled |
| Reconnect | Hello | Proof | Restore traffic → Online | Schedule retry → Backoff | Stop reconnect → Offline |

A call leaves the parent phase, runs its transition actions, enters the owner, then enters the child from the outside in. Child history starts empty. While the child is active it receives the input events. A retry can change its leaf while retaining the owner. On return, the same dispatch completes the child transition, exits the remaining child path from the inside out, exits the owner, runs the site's continuation actions, and enters its destination. Lean proves that substituting concrete destinations and actions at every call and exit preserves the final configuration and ordered action list for every trace. [Composition and inlining proof](../Lean/LeanGoFsm/Subchart.lean)

A caller can define `ownerFallback site event` to return a parent destination and its transition actions. Dispatch first tries named handlers on the child's active path, including a silent `some (.stay [])`. A named owner route comes next. If the owner declines, the nearest eligible child wildcard executes. A complete miss leaves the state unchanged and Go's `Enabled` returns false.

For example, `Cancel` in `ProvisionProof` emits `CancelProof → EndHandshake → CloseSocket → DiscardEnrollment → NotifyCaller` and lands in `ProvisionCancelled`. The child exits from leaf to root before the owner releases its socket. A reconnect caller takes its own route to `Offline`. The proof-phase wildcard accepts both `Fresh` and `Cancel`. It handles `Fresh` by resetting the handshake on the original socket. On `Cancel`, the owner’s named cancellation route takes precedence. In `Hello`, the child handles the same event with a silent stay. Go reports it enabled, returns the active child, and the original socket can still exchange data.

Export `child.table workflows wellFormed stateName eventName actionName` with `specialize_fsm`. Give each stable state a name that distinguishes the site, leaf, and any history slots. In Go, a restored `ProvisionProof` and a restored `ReconnectProof` both resume the proof phase, then return to their own caller. Run `bash tests/subchart/verify.sh` to generate the machine in a separate Go module and exercise both ports and outcomes with `go test`. [Extraction proof](../examples/subchart/proof/DeviceProofs.lean) · [Go acceptance test](../tests/subchart/device_test.go)

## Generate a Go package

Define a named table with `def table := chart.table wellFormed stateName eventName actionName`. Give each reachable configuration a unique, stable identifier that includes its history. Declare `specialize_fsm Workflow from table` in the extraction module. It emits the ordinary flat DSL definitions for reachable configurations, and a `Workflow.startResult` root. Include that root in the proof contract to expose `Start() (State, []Action)` in Go. Use `Start` once when creating a workflow. Resume from the saved state with `Step`.

Specialization runs while elaborating the machine. The extracted transition contains a flat case table. Bind the particular specialized table back to the statechart in the model's proof contract, so changing the generated table also requires passing its correspondence proof.

The upload model supplies node names alongside its flat table to expose membership queries in Go.

```lean
def nodes := chart.nodePaths stateName shortName
-- In the extraction module:
specialize_fsm Upload from UploadChart.table with_nodes UploadChart.nodes
```

Select the `Upload.inState` root in the proof contract. The resulting `InState(state, node)` tests the root-to-leaf path for the active configuration. History slots determine which leaf to restore on a later transition. The upload contract proves membership for every configuration and node using the original chart's path.
