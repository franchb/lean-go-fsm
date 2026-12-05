# FSM features worth adding for Go projects

Research baseline, 5 December 2026. The checkout is [v0.1.0-alpha.22](https://github.com/franchb/lean-go-fsm/tree/v0.1.0-alpha.22). Start with **conformance tests that other Go modules can run**. The first hierarchy extension I would build is **a parent-defined transition to a descendant that keeps the parent active**. Both can deliver a useful result through the existing generated Go package.

The baseline already includes inherited handlers, explicit re-entry, shallow history, typed guards and effects, routed and synchronized products, versioned snapshots, finite-model diff witnesses, concrete typed replay, and a shared SQLite outbox. The chart interpreter handles one external event at a time with one active leaf. The Go runner delegates serialization to its owner. The ten proposals below use these as starting points. [Released features](../README.md#features) · [Chart semantics](statecharts.md) · [Runner](../runner/runner.go) · [Previous research](../ROADMAP.md#research-behind-the-milestones)

## Adoption in existing Go modules

### 1. Export conformance tests for a consumer's own handler

XState generates paths for model-based testing. This repo already checks example packages against Lean and finds shortest differences between versions. A Go service needs a different artifact, a set of event sequences it can submit through its own HTTP handler or controller in `go test`. Each fixture should carry its starting state, inputs, expected states, and ordered actions. [XState](https://github.com/statelyai/xstate) · [XState path generation](https://stately.ai/docs/xstate/v5/graph) · [Existing oracle harness](../internal/oracletest/oracle.go)

**Lean gain.** Check that replaying each fixture produces its recorded observations and that every explicitly handled transition from a reachable finite state occurs in at least one fixture. Count explicit silent self-loops as handled. Typed guard coverage needs its own payload partition.

**Go acceptance test.** Run the order fixtures through a separate module's handler with a recording payment adapter. Swapping the handler's Pay and Cancel mappings must fail a fixture. The consumer runs the exported cases with Go alone.

### 2. Import a small declarative Go transition table

`looplab/fsm` users already declare events with source and destination states in Go. Accept a literal, callback-free subset through `go generate` and show the normalized rows for review. Reject duplicate state/event keys and unsupported callbacks at import. This gives a team with an existing table a way to adopt its first proof without manually maintaining a second table. [looplab event declarations and dispatch](https://github.com/looplab/fsm/blob/v1.0.3/fsm.go) · [Current Lean declaration](../README.md#declare-a-flat-machine)

**Lean gain.** Give the normalized rows a lookup semantics. Prove for every declared state and event that the compiled machine agrees on availability and destination, including missing rows and explicit self-loops. The Go parser and the upstream library's errors and callbacks sit outside this theorem.

**Go acceptance test.** For a pinned callback-free fixture, compare upstream `Can` and the resulting state with generated `Enabled` and `Step` for every pair. Include a multi-source declaration, a missing pair and a self-loop.

### 3. Serialize commands from concurrent Go callers

An HTTP request, timer and shutdown hook can all dispatch to the same in-process machine. The current runner expects its owner to serialize calls. Go precedents include queued firing in stateless and the etcd Raft node loop that feeds incoming messages and ticks to one state machine. An optional per-instance mailbox could record admission order and return each caller its own result. [qmuntal/stateless firing modes](https://github.com/qmuntal/stateless/blob/master/modes.go) · [etcd Raft node loop](https://github.com/etcd-io/raft/blob/main/node.go) · [Existing runner](../runner/runner.go)

**Lean gain.** Model admission, successful save and failed save. After each processed prefix, prove that the published state and concatenated actions equal a serial run over the successfully saved commands in admission order. A failed save contributes no actions and leaves the next command at the last committed state.

**Go acceptance test.** Race two senders, record the admission order, and inject a save failure. Check states, actions and caller receipts against that order under `go test -race`. The queue proof specifies the behavior the Go synchronization must implement.

### 4. Prove a typed snapshot migration preserves future behavior

Temporal's Go SDK replays histories for upgrade testing. Here, the migration helper rewrites control-state IDs and typed replay compares supplied inputs. A worker that changes the representation of a pending upload also needs to know whether it will cancel and arm the same attempts after migration. [Temporal Go history replayer](https://github.com/temporalio/sdk-go/blob/main/worker/worker.go) · [Control snapshot migration](../migration/migration.go) · [Current typed replay](../README.md#replay-concrete-typed-inputs)

**Lean gain.** Define a relation between old and new control **and data**. Prove migration establishes it for every valid old snapshot. For every shared typed input, related states agree on availability and observable effect arguments in order, and their successor states remain related. Induction gives compatibility for every future finite input stream under that relation.

**Go acceptance test.** Restore a waiting upload written by the old binary, migrate its attempt representation and replay a stale acknowledgement followed by the matching one. Change only the emitted timer ID in a candidate model. The proposed proof contract must fail even when the finite tables agree. Go tests also exercise the actual snapshot codecs.

## Hierarchical machines in Go services

### 5. Change a descendant while keeping its parent active

A client can own a socket in `Connected` and handle `RestartHandshake` once there for all of its children. Today a targetless handler cannot select a new child, and an external transition declared on `Connected` exits and re-enters it. Qt and SCXML specify an internal transition from a compound source to a proper descendant. [Current transition constructors](../Lean/LeanGoFsm/Statechart.lean) · [Qt transition types](https://doc.qt.io/qt-6/qabstracttransition.html#transitionType-prop) · [SCXML transition semantics](https://www.w3.org/TR/scxml/#transition)

**Lean gain.** Prove the transition retains the entire path through the declaring parent, runs exit and entry actions only below it, and preserves its history slot. Prove the specialized flat machine returns the same leaf and ordered actions. A connection model can then prove that restarting its handshake emits neither `CloseSocket` nor `OpenSocket`.

**Go acceptance test.** Dispatch the same parent handler from two different leaves, including a restored connection. Compare the full action list and count socket opens and closes in a fake transport.

### 6. Finish a child and settle automatic transitions in one call

A checkout's last validation child can finish, notify its parent and enter `ReadyToCharge` before the next HTTP command. Runpod's Go HSM documents parent completion. SCXML also defines eventless transitions and an internal event queue, and permits a macrostep that runs forever. Start with a restricted model that always settles. [Runpod final states](https://github.com/runpod/hsm#final-states) · [SCXML execution algorithm](https://www.w3.org/TR/scxml/#AlgorithmforSCXMLInterpretation)

**Lean gain.** Require a decreasing measure over the internal configuration, including pending completion events. Prove that every accepted external input reaches a stable configuration in finitely many internal steps, with one deterministic action trace under the declared priority. This preserves a total Go-facing step.

**Go acceptance test.** One call for the final validation returns the stable checkout state and its ordered actions. A cyclic pair of unconditional transitions must fail model verification before generation.

### 7. Defer incoming commands until a state exits

A reconnecting Go client may need to hold a configuration change received during its handshake. The durable outbox already retries **outgoing effects**. This proposal saves **incoming commands** with the machine and re-offers them under a documented FIFO policy. Runpod HSM and Boost.Ext SML expose event deferral. [Runpod event deferral](https://github.com/runpod/hsm#event-deferral) · [Boost.Ext SML tutorial](https://github.com/boost-ext/sml/blob/master/doc/tutorial.md)

**Lean gain.** For a bounded queue with explicit overflow rejection, prove that every admitted command ID is accounted for exactly once as pending or consumed, that a deferred command produces no command effects before release, and that a released batch is re-offered in admission order. IDs identify unique admissions. Reaching a releasing state is a separate progress assumption.

**Go acceptance test.** Defer A and B, reject C at capacity, persist, restart, then complete the handshake. The service must see A then B with their original payloads.

### 8. Bind asynchronous child work to a state and attempt

A Go worker starts a scan, cancels it on leaving `Scanning`, and starts another on re-entry. A late result from the first scan can otherwise complete the second. Temporal's Go sample awaits a child workflow result. XState's C# implementation describes start/stop effects and drops stale child completions using incarnation tokens. The upload's attempt-checked timers provide a local precedent. [Temporal Go parent workflow](https://github.com/temporalio/samples-go/blob/main/child-workflow/parent_workflow.go) · [XState child lifecycle](https://github.com/statelyai/xstate-csharp/blob/main/README.md) · [Upload proof claims](../examples/upload/proof-contract.json)

**Lean gain.** With fresh attempt IDs persisted across restore, prove that only the currently owned child's success or failure can advance the parent. Exiting invalidates the attempt and emits its cancellation intent. A duplicate completion after consumption is silent.

**Go acceptance test.** Cancel scan 7, restart with scan 8 active, then inject success for 7 and twice for 8. Exactly one parent completion is emitted. The adapter exercises cancellation and result delivery with a fake worker.

### 9. Resume a nested workflow using deep history

For an upload in `Transfer / Sending / AwaitAck`, shallow history can remember `Sending` and still enter its default child on resume. Deep history remembers `AwaitAck` itself. This matters when entering the default child would send the part again. Go's `stateforward/hsm.go` exposes both history forms. [Go HSM model API](https://github.com/stateforward/hsm.go) · [Current history semantics](statecharts.md) · [SCXML history](https://www.w3.org/TR/scxml/#history)

**Lean gain.** For single-leaf charts, prove that a deep-history target enters the last leaf saved for that composite, or its declared initial leaf on first use. Include the history slot in the flattening and restart correspondence so the resumed action trace is determined by the saved configuration.

**Go acceptance test.** Pause two uploads in different grandchildren of the same composite. Round-trip each through JSON and resume. Only the upload whose saved leaf requires sending should emit `SendPart`. Measure the growth in reachable configurations before adopting the larger table.

### 10. Resolve competing transitions across parallel regions

The rollout example already updates two components from one observation. The missing case is a common parent with two active regions where one transition exits the parent while another wants to act locally. A Go deployment controller needs a rule for simultaneous abort and promotion. Boost.Ext SML illustrates orthogonal regions. SCXML defines conflicts via intersecting exit sets and specifies priorities. [Existing synchronized product](../README.md#apply-one-observation-to-both-components) · [Boost.Ext SML regions](https://github.com/boost-ext/sml/blob/master/doc/tutorial.md) · [SCXML](https://www.w3.org/TR/scxml/)

**Lean gain.** For an explicit priority policy, prove that the selected transitions have disjoint exit sets, the next active configuration is legal, and region traversal cannot change the published result when the declared priority and action order are held fixed. In the deployment model, prove that a winning abort suppresses every promotion action for that observation.

**Go acceptance test.** From a restored two-region rollout, apply one observation that enables both abort and promotion. Check the exact exit/action order. On independent observations, require agreement with the existing product.

## Suggested first release

Ship the finite conformance fixtures against a separate Go module first. A team can add these to CI with its current handler and see a deliberately broken mapping fail. Then implement the parent-to-descendant transition against the connection example. It has a small semantic surface and an observable payoff, preserving a live socket across a handshake retry. For teams already upgrading persistent workers, the typed migration contract is the highest-value follow-up.

Each Lean claim above is a proposed theorem about modeled inputs, states and emitted actions. Bind it to the extracted roots in a proof contract and run the corresponding Go acceptance test through the public API. Go synchronization, codecs, storage transactions and external I/O still need integration tests. [Existing proof and extraction boundary](../README.md#what-is-and-is-not-guaranteed)
