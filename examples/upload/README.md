# Resumable upload

The Go caller uploads one part at a time. The verified machine owns the pending part, attempt identifier, active phase, and deep history. A service supplies typed inputs and executes the returned actions in order.

```go
session, _ := upload.Start()
session, actions := session.Apply(machine.InputBegin(42)) // SendPart
session, actions = session.Apply(machine.InputSent(10))   // ArmTimer
session, actions = session.Apply(machine.InputPause())     // CancelTimer
saved, err := json.Marshal(session)
if err != nil { return err }
// After the application has read the saved bytes from durable storage.
var resumed upload.Session
if err := json.Unmarshal(saved, &resumed); err != nil { return err }
resumed, actions = resumed.Apply(machine.InputResume(11))    // ArmTimer
resumed, actions = resumed.Apply(machine.InputTimeout(10))   // no actions
resumed, actions = resumed.Apply(machine.InputAck(42, 11))   // CancelTimer, Commit
```

`Live` handles cancellation for Idle, both transfer phases, and Paused. `Transfer` owns a deep-history slot for its `Part` composite and its two leaves. Resume returns to `Sending` with `SendPart`, or to `AwaitingAck` with `ArmTimer`. Fresh sent/resume identifiers must exceed the last accepted identifier. An acknowledgement must match both the pending part and attempt. A late timeout can trigger a retry only while its attempt is current and the machine is waiting. At the maximum identifier, the caller can still acknowledge or cancel.

On this nested chart, deep history adds four reachable configurations and nine handled state/event pairs over shallow history. The published alpha.22 upload placed the two leaves directly under `Transfer`. Its 13 state IDs and 27 transition rows also describe the new deep-history upload. [Table-size comparison](../../docs/statecharts.md#resume-a-nested-state-with-deep-history)

The [SQLite recovery example](durable/README.md) runs the upload and its delivery worker in separate processes and tests recovery from a hard kill.

For durable delivery, persist the proposed session and its ordered actions in one transaction with a sequence number. Have a worker deliver pending actions using a stable idempotency key such as upload ID, sequence, and action index. Cancel the previous attempt's timer and arm the new attempt's timer from their respective session data. If the process crashes after performing an effect, the worker may deliver it again. The Go adapter, database, clock, and external effect handlers are outside the Lean proofs.

After restoring a session, an HTTP handler can inspect it before dispatching another event.

```go
commands := machine.EnabledEvents(resumed.State)
canAck := machine.EnabledInput(resumed.State, resumed.Data, machine.InputAck(42, 11))
transferring := machine.InState(resumed.State, machine.NodeTransfer())
```

While paused, the available commands are Resume and Cancel. After resuming an upload that was awaiting an acknowledgement, Transfer is active again and the acknowledgement must match the pending part and attempt.

The [statechart](source/UploadChart.lean) defines the hierarchy. The [input policy](source/Upload.lean) classifies payloads and updates data. The [proof contract](proof-contract.json) binds the specialized flat table to the hierarchical interpreter and checks stale inputs and restart behavior. CI builds the Lean reference executable and compares the Go observations after every event in fuzzed traces.

## Upgrade a saved upload

The opt-in `snapshotv2` codec stores the attempt ID in `attemptHigh` and `attemptLow`. Each field fits exactly in a JSON reader that uses IEEE 754 doubles, even when the full ID exceeds 2⁵³. The existing `upload.Session` codec writes the original format. Upgrade readers before writing v2 snapshots.

```go
v2, err := snapshotv2.Migrate(oldJSON)
if err != nil { return err }
session, err := snapshotv2.Unmarshal(v2)
if err != nil { return err }
state, data, effects := machine.StepEffects(session.State, session.Data, input)
nextJSON, err := snapshotv2.Marshal(upload.Session{State: state, Data: data})
```

The [compatibility claim](proof/UploadMigration.lean) relates the complete control configuration, including the saved leaf, and the exact part and attempt. Every future typed input has the same availability and ordered effect payloads, and the resulting sessions stay related. Normal generation checks this claim alongside the other upload proofs. The [upgrade test](../../tests/upgrade/typed-migration.sh) checks the frozen Lean model against the published module and exercises the Go JSON boundary in separate writer and reader processes.
