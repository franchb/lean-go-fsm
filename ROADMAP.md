# Roadmap

The flat FSM, Lean proofs, Go extraction, and oracle tests are available on the default branch. The next milestones cover adoption by Go services that restart, handle nested workflows, and receive data from the outside world. Each milestone below has a release criterion.

## 1. Start, inspect, and restore a flat machine

Released in [v0.1.0-alpha.1](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.1).

- Generate `Initial()` from the declared Lean initial state. Expose which state/event pairs have explicit handlers, including handlers that deliberately stay in place and emit nothing.
- Give snapshots a machine identity, schema version, and stable symbolic state identifiers. Reject unknown versions, machines, and states. Exercise JSON persistence through the public Go API.
- In a separate Go module, restore every state and run the rest of an event stream. Compare with uninterrupted execution. Include a model whose initial state is the second constructor.
- Publish the first tagged FSM module after the consumer and proof checks pass.

## 2. Hierarchical state machines

Implemented in the [interpreter and flattening proofs](Lean/LeanGoFsm/Statechart.lean) and the [specializer](Lean/LeanGoFsm/Specialize.lean). The [executable hierarchy cases](tests/Statechart.lean) check the chosen semantics.

Define a tree with one active leaf, explicit initial children, and child-before-parent transition lookup. Specify the least common ancestor used for exit and entry, explicit re-entry, transition actions, and shallow history with a first-use default. Document the supported subset and its differences from UML and SCXML.

Prove in Lean that flattening preserves the final configuration and the ordered action trace for every event stream. Include history in the configuration and expose startup entry actions. Restoring a snapshot resumes the saved configuration without replaying startup actions. Extract the flat transition function and compare it against the hierarchical interpreter.

## 3. Typed events, guards, and timers

Implemented in the [typed-input policy](Lean/LeanGoFsm/Inputs.lean). The [upload proofs](examples/upload/proof/UploadProofs.lean) bind the payload checks and timer behavior to the extracted example.

Support events carrying application data and pure guards over that data. Keep finite control and the event classes used by exhaustive proofs separate from payload values. Make guard coverage and determinism checkable. Represent timer operations as ordered actions and timeout delivery as an event with an attempt identifier. Prove that a late timeout from a previous attempt cannot advance the workflow.

## 4. Resumable upload in a Go application

Implemented in the [resumable upload](examples/upload/README.md). The [separate Go consumer](tests/consumer/upload_test.go) tests a paused upload across a restart.

Ship an independently consumable example with typed acknowledgements, a parent cancellation handler, pause/resume using shallow history, and a cancelled timer firing late. Compare Go runs with Lean at each event and at every snapshot boundary in the test traces. Check that restart preserves pending work and action order. Document how the Go caller persists effects and handles retries.

Parallel regions and deep history are deferred until an application requires them. Parallel regions need a transition-conflict policy. Eventless transitions would also need a termination argument to preserve a total step.

## 5. Model inspection for Go services (alpha.3)

An upload HTTP handler needs to list commands such as Pause and Cancel, decide whether a particular acknowledgement matches the pending part and attempt, and display the active transfer phase. The generated package exposes three read-only queries.

| Query | Release criterion |
| --- | --- |
| `EnabledInput(state, data, input)` | Classify the payload using the dispatch guards. Prove that the result agrees with hierarchical handler selection for every state, data value, and input. An explicit no-op counts as handled. |
| `EnabledEvents(state)` | List handled finite event kinds once, in declaration order, including inherited handlers. |
| `InState(state, node)` | Test membership in the active leaf's path. A paused workflow can remember Transfer while its active path excludes Transfer. |

The [Go consumer tests](tests/consumer/upload_test.go) exercise all three queries before and after JSON restore, including matching and stale acknowledgements, inherited commands, and an inactive remembered child. A [generated order fixture](tests/consumer/verify-initial.sh) checks an explicitly handled no-op. The [upload proof contract](examples/upload/proof-contract.json) records the handler-selection and active-path theorems.

## 6. Recover upload actions after a crash (alpha.4)

An upload can reach Done and still owe its caller a Commit action. The [SQLite example](examples/upload/durable/README.md) saves each versioned session and its ordered actions in one transaction. Its worker replays pending actions using the upload ID, transition version, and action index as the stable delivery key.

The [crash tests](examples/upload/durable/crash_test.go) kill a worker before transaction commit, after commit but before delivery, and after an external effect but before its acknowledgement. On restart, pending effects must reach an idempotent destination in emission order, with one logical Commit. Lean proves the modeled transitions and action order. Go integration tests cover SQLite, delivery and restart.

## 7. Recover acknowledgement deadlines (alpha.5)

An upload waiting for an acknowledgement needs to retry even when the service is offline at its deadline. The [SQLite worker](examples/upload/durable/README.md) persists an absolute deadline and attempt ID with the upload transition. It scans overdue deadlines on startup and commits the timeout, next snapshot and ordered actions atomically.

The [restart tests](examples/upload/durable/timer_restart_test.go) stop the worker one second before expiry and restart it ten minutes later. A still-waiting attempt emits one retry. Acknowledged and superseded attempts emit none. The suite also kills the worker inside the retry transaction and after its commit.

## 8. Review the finite control model (alpha.6)

A Go reviewer should be able to inspect a workflow change in a pull request. Export stable constructor IDs, the initial state, and one transition per explicitly handled state/event pair with its target and ordered actions. Keep shallow-history configurations distinct and preserve explicit no-ops.

The CLI renders the table as deterministic Graphviz DOT. CI regenerates the [order](examples/order/model.dot), [connection](examples/connection/model.dot) and [upload](examples/upload/model.dot) graphs and checks every edge against the public Go machines. The upload graph distinguishes the two resume targets and shows CancelTimer before SendPart on retry.

## 9. Review model upgrades (alpha.7)

A paused upload can span a deployment. Compare two finite-control exports by stable IDs to identify dropped states and changed resume behavior. A CI check should flag old state snapshots that require a migration. Exercise the prediction by restoring a saved upload in a second generated Go package and checking the resumed target and ordered actions.

The [upgrade consumer](tests/upgrade/verify.sh) pins the old public Go module to alpha.6. Its revised model resends a pending part on resume and renames the other paused configuration. CI checks that the former snapshot restores with the reported new behavior, the latter requires migration, and both versions’ action sequences match the diff.

## 10. Migrate renamed states across deployments (alpha.8)

Review a one-to-one map for every removed state ID, compare both models under those names, and migrate the generated v1 control snapshot in Go. The release criterion is to restore an old paused upload and an old connecting socket with the same helper, then check the first resumed transition and ordered actions in each revised package. Applications choose when to persist the result after retiring old writers.

The [two-version consumer](tests/upgrade/testdata/migration_test.go) checks the same public helper against both models. It also checks byte-for-byte idempotence and verifies that the upload’s independent change from rearming a timer to resending a part still appears in the reviewed diff.

## 11. Compose two independent machines (alpha.9)

A Go rollout controller tracks two observations for the same pod: container readiness and load-balancer target health. Compose two machines with a pair of states and disjoint event and action tags. Prove that each component's final state and ordered actions agree with its own run on the projected input stream, starting from any saved pair. Extract the product as one Go package and check readiness across a restart in both observation orders and after either condition is revoked.

The [rollout model](examples/rollout/README.md) exports one flat Go package for the pair. Its proof contract binds both projections and readiness to the extracted model. CI checks every generated transition against the component model, fuzzes interleavings, and restores the partially ready state in a separate Go consumer.

## 12. Emit actions when a state predicate changes (alpha.10)

A rollout controller needs one notification when both observations become positive and another when readiness is lost. Append a tagged action after the base actions on each predicate change. Prove that erasing those actions recovers the original run, and that the remaining notifications are exactly the crossings from the starting state. Restore a ready snapshot, replay a duplicate observation, then revoke and regain readiness. The entire run must emit `BecameReady`, `LostReady`, and `BecameReady` in that order without an additional persisted flag.

The [rollout consumer](tests/consumer/rollout_test.go) checks both component actions and readiness actions across a v1 JSON restore. The [proof contract](examples/rollout/proof-contract.json) covers every starting pair and event list.

## 13. Apply a whole observation in one step (alpha.11)

A Go controller can receive a single Pod update in which both container readiness and target health change. Drive two machines from that one observation, return left actions followed by right actions, and check aggregate readiness once on the resulting pair. Prove that each component's state and ordered actions agree with its standalone run from any restored pair.

Restore an alpha.10 `ContainersOnly` snapshot and observe `TargetOnly` in one step. Expect only the two component actions. Replaying that observation must be silent. Observing `BothReady` next must append exactly one `BecameReady` after `ContainersChanged`.

The [rollout proof contract](examples/rollout/proof-contract.json) binds the final pair and full action list to each whole observation. The [Go consumer](tests/consumer/rollout_test.go) restores the [alpha.10 snapshot](tests/consumer/testdata/alpha10-containers-only.json) and exercises the swap, replay and subsequent readiness change.

## 14. Replay a change between model versions (alpha.12)

A worker can restore a paused upload after deployment and send a part where the previous version would have armed a timer. Add `diff --witness` to find a shortest sequence of shared finite events that changes the state, ordered actions, or handler availability. Support the declared initial states and a persisted old state ID, including its reviewed rename.

Replay the reported sequence through both Go packages in the upload upgrade fixture. From startup the trace must be `Begin, Sent, Pause, Resume`. From the saved acknowledgement pause it must be just `Resume`. Compare the alpha.10 and alpha.11 rollout exports as a control. The structural report should list the four added observations and the four shared events should give no witness.

The [two-version consumer](tests/upgrade/testdata/witness_test.go) replays the CLI's JSON through both generated `Step` and `Enabled` APIs. The same check compares the public alpha.10 and alpha.11 rollout models.

## 15. Replay concrete typed inputs across upgrades (alpha.13)

An upload worker can change which part numbers it accepts while exporting the same finite control table. Restore two Go versions from the same snapshot, run a supplied sequence through their typed input APIs, and report the first difference in availability, resulting state, application data or ordered actions.

Exercise a multipart guard at parts 0, 1, 10,000 and 10,001 from fresh idle snapshots. From a saved waiting upload, replay a stale acknowledgement followed by the matching one. A successful replay covers the supplied snapshot, inputs and comparison of application data.

## 16. Capture typed effect arguments (alpha.14)

A restarted Go worker must cancel the timer for the paused attempt and arm the timer for the resumed one. Let each model attach typed arguments to its ordered actions at emission. Prove erasing the arguments recovers the full typed-input run. Expose an optional generated Go API alongside `Step` and `StepInput`.

Queue `CancelTimer(7)` and `ArmTimer(8)` before stopping the writer. Restart the worker, deliver both in order, and send a delayed timeout for attempt 7. Compare a candidate that changes only an effect argument during upgrade replay.

The [restart test](examples/upload/durable/effects_restart_test.go) checks the payload received by the destination after a process restart. The [two-version replay](tests/upgrade/testdata/effects_test.go) compares captured timer arguments across separately generated Go packages.

## 17. Deliver queued effects across payload upgrades (alpha.15)

A Go worker can restart after a deployment with undelivered effects from the previous binary. Keep the delivery IDs, order and captured arguments when the payload schema changes. Application-defined decoders read each wire version. An unknown version leaves the oldest row in place until a compatible worker resumes delivery.

The [upgrade test](tests/upgrade/outbox.sh) writes pending timers with released alpha.14, drains them with the new worker, and rolls back to the old worker with new rows still queued. The [durable queue tests](examples/upload/durable/payload_test.go) check an unknown version across restart.

## 18. Retry incoming commands after a lost response (alpha.16)

A Go webhook consumer can commit a transition and lose its response before the sender sees it. The SQLite upload adapter accepts a caller-supplied command ID and atomically records the committed version with the transition and its effects. A redelivery returns that original receipt. IDs are scoped to each upload.

The [restart and concurrency tests](examples/upload/durable/commands_restart_test.go) replay a command from version 3 after the upload reaches version 5 and submit duplicates from two database connections. The retry returns receipt 4 and preserves the pending effects. The concurrent callers share a single transition.

## 19. Deliver effects concurrently across workflows (alpha.17)

A Go multipart-upload worker can spend seconds sending a part to object storage. Other uploads sharing its database must be able to accept commands and deliver effects during that call. The SQLite adapter takes a short transaction to lease the oldest pending effect per upload. Each acknowledgement checks the attempt's token and expiry.

The [two-worker test](examples/upload/durable/lease_test.go) blocks A's handler while B commits `ApplyOnce` and delivers its action. At the exact lease expiry, a second worker reclaims A's original action ID. The stale acknowledgement fails, and A's remaining effects become available in order after the replacement acknowledges the head. The [crash test](examples/upload/durable/crash_test.go) exercises lease recovery across process restart.

## 20. Discover pending effects after restart (alpha.18)

A Go HTTP service can commit an upload command and exit before its delivery worker learns the upload ID. A worker opening the database can call `DeliverAny` to find and lease an eligible head across all uploads in one transaction. An active lease holds later effects for that upload in order while other uploads progress.

The [fresh-worker test](examples/upload/durable/discovery_test.go) queues A1, A2, and B1. A worker opening the existing database discovers B1 while A1 is leased. At exact expiry it reclaims A1 with the same delivery ID and payload. The original worker’s stale acknowledgement leaves the replacement lease intact. A2 is delivered after A1 is acknowledged.

## 21. Persist a destination’s retry delay (alpha.19)

A Go webhook relay can receive an HTTP 429 from one destination while another destination is healthy. A handler can return `RetryAfter` to either SQLite delivery API. The current lease holder records the retry deadline. A worker can still discover other uploads, and the deferred upload keeps its effects in emission order.

The [fake-clock tests](examples/upload/durable/retry_restart_test.go) defer A1, close the store and discover B1 after restart. At the exact deadline A1 retries with its original ID and payload before A2. A stale worker requesting a one-hour delay cannot overwrite its replacement’s three-second deadline.

## 22. Park and repair a failed delivery (alpha.20)

When a customer rotates a webhook credential, a Go relay can park the failed effect with a reason and continue delivering to other customers. An operator can inspect each parked action and requeue the matching parking occurrence after repair. Requeue preserves the original action ID, payload, and position.

The [recovery tests](examples/upload/durable/park_restart_test.go) park A1, restart a day later, and deliver B1 while A2 remains behind A1. After requeue, the worker delivers A1 with its original ID and payload, then A2. A stale acknowledgement or park request cannot modify the replacement lease.

## 23. Renew an active delivery lease (alpha.21)

A Go backup worker can still be sending an object part when its original lease expires. Its handler can call `durable.Renew(ctx)` on progress. The store extends only that attempt’s lease, and a fresh worker can continue to deliver effects for other uploads.

The [two-worker tests](examples/upload/durable/renewal_timeline_test.go) renew A1 at 45 seconds. At 60 seconds another worker finds B1 while A2 remains behind A1. The original worker can acknowledge at 90 seconds. If it stops renewing, the second worker reclaims the same A1 at exactly 105 seconds, and the stale renewal and acknowledgement both fail.

## 24. Share the transactional SQLite outbox across machines (alpha.22)

A checkout worker can exit after its processor accepts a charge and before its local acknowledgement commits. Upload and order now enqueue effects in the transaction that saves each workflow snapshot. The shared worker leases effects in per-instance order. The application supplies the payload codec and the destination uses the stable action ID for idempotency. [Shared outbox](sqliteoutbox) · [Order adapter](examples/order/durable/store.go)

Release checks cover a charge retried with the same ID and amount before a refund, a failed second effect that rolls back the state and the first effect, and a parked alpha.21 upload action requeued with its original ID and token. [Checkout restart](examples/order/durable/checkout_test.go) · [Atomic rollback](examples/order/durable/rollback_test.go) · [Published-worker upgrade](tests/upgrade/outbox.sh)

## 25. Test a Go handler with Lean-checked conformance fixtures

An order service can route a payment to the wrong command even when its generated machine is correct. The `fixtures` command exports paths from startup. Lean checks every expected state and ordered action list, and verifies coverage of all reachable handled state/event pairs. The [checkout consumer](tests/consumer/checkout/handler_test.go) runs those paths through its own HTTP routes and catches a payment routed to cancellation. [Usage](README.md#test-a-go-handler-against-the-model) · [Plan and acceptance criteria](https://github.com/franchb/lean-go-fsm/issues/66)

## 26. Retry a handshake while retaining its connection

A parent-defined internal transition can select a proper descendant while retaining the path through the declaring parent and its history slot. The connection model uses it to retry a handshake from either connected leaf. Its proof contract checks the specialized machine against the interpreter for every event stream and proves the exact retry actions. The Go consumer restores a handshake snapshot, retries, and counts one socket open across both retries and one close at shutdown. [Chart semantics](docs/statecharts.md) · [Connection proof contract](examples/connection/proof-contract.json) · [Consumer test](tests/consumer/handshake_test.go) · [Issue #66](https://github.com/franchb/lean-go-fsm/issues/66)

## Research behind the milestones

The [Go FSM feature-gap survey](docs/go-fsm-feature-gaps.md) compares the alpha.22 release with Go and cross-language projects. Each candidate includes a Go use case, a proposed Lean theorem and a consumer acceptance test.

- Go callers use event availability, hierarchy, and explicit re-entry in [looplab/fsm](https://github.com/looplab/fsm) and [qmuntal/stateless](https://github.com/qmuntal/stateless).
- [stateforward/hsm.go](https://github.com/stateforward/hsm.go) provides Go examples of history and timers. [SCXML](https://www.w3.org/TR/scxml/#history) specifies shallow history.
- [XState pure transitions](https://github.com/statelyai/xstate/blob/7a3d82beb766fdc34c183b93e60bc0e867794183/packages/core/src/transition.ts) return the initial configuration and actions. Its [persistence documentation](https://stately.ai/docs/xstate/v5/persistence) distinguishes startup from restoration.
- The [Lotus sealing workflow](https://github.com/filecoin-project/lotus/blob/ba38db3175aa13e7b2a21c17e2e407e7706ab1f1/storage/pipeline/fsm_events.go) illustrates real Go events carrying data.
