# Delivering upload actions with SQLite

The model captures each effect’s part and attempt when the input arrives. Pausing attempt 7 queues `CancelTimer(7)`. Resuming as attempt 8 queues `ArmTimer(8)`. A restarted worker reads both payloads in order. [Subprocess restart test](effects_restart_test.go)

The store puts a versioned upload snapshot and its ordered actions in one SQLite transaction. Load the session and pass its version to `Apply`. If two callers submit against the same version, one succeeds and the other receives `ErrConflict`. After a lost response, reload the snapshot to reconcile the command.

Call `DeliverNext` until it reports an empty queue. Each delivery includes the saved part and attempt, plus an ID made from the upload ID, transition version and action index. On failure the oldest action remains pending. A receiving system must record the ID and apply the logical effect atomically to make repeated deliveries harmless.

### Retry a command after a lost response

Pass a stable command ID to `ApplyOnce(ctx, uploadID, commandID, expectedVersion, input)` when a request can be redelivered. It returns the committed transition version. The receipt, snapshot, deadlines and outbox writes share one SQLite transaction. An identical retry returns the original version, even after other commands advance the upload. Two workers submitting the same command concurrently receive the same version.

Use a fresh ID for each distinct command within an upload. Reusing an ID with different input returns `ErrCommandReuse`. A new ID with a stale expected version returns `ErrConflict` and can be retried. The store retains receipts for the life of the upload. Existing databases gain an empty receipt table on open. Receipt tracking starts with commands submitted through `ApplyOnce`.

The [lost-response test](commands_restart_test.go) kills the submitting worker after commit, advances the upload and retries the original command after restart.

### Upgrade a worker with pending effects

Alpha.13 and alpha.14 wrote unwrapped JSON objects such as `{"Part":42,"Attempt":7}`. The worker treats these as payload version 1. New writes use version 2, for example `[2,{"part":42,"attempt_id":8}]`. Both decoders recover the original arguments. Reading a legacy row requires no database rewrite, and the payload version is independent of the transition version in the delivery ID.

If the first pending row uses an unknown version, `DeliverNext` returns `false` and a wrapped `*effectpayload.UnknownVersionError`. The handler receives nothing and later actions for the same upload wait behind that row. Resume delivery with a worker that understands the version. An alpha.14 worker also stops safely when it encounters a new array payload. Run `bash tests/upgrade/outbox.sh` to exercise the upgrade and rollback using the released alpha.14 worker.

### Worker and timer behavior

This example holds SQLite’s writer lock while the handler runs. That serializes all writers sharing the file, including independent uploads. Use bounded handlers and a separate destination for effects. The application owns retry scheduling and resumes draining after restart.

Each ArmTimer persists an absolute acknowledgement deadline with the transition. The default delay is 30 seconds. Use `OpenWithOptions` to set the delay for new attempts or supply a clock. Relaying the outbox or reopening the store preserves the saved deadline. CancelTimer removes the matching attempt’s deadline in the same transaction.

Run `demo wait "$dir" 2s` on a fresh directory to leave an upload awaiting an acknowledgement. Run `demo timers "$dir"` in a second process. It checks overdue attempts at startup and polls every 250 ms while idle. After expiry, `demo drain "$dir"` delivers the original actions followed by CancelTimer and one SendPart retry. Stop the timer worker with Ctrl-C.

Applications can call `Store.FireDue` to process one due deadline or `Store.RunTimers` to keep polling. Timer consumption, the timeout transition, and the new outbox rows share one SQLite write transaction. An acknowledgement that commits first removes its deadline.

Stop alpha.4 writers before opening a database with alpha.5. Alpha.4 saved no arm timestamps, so an active legacy waiter becomes due on first upgrade. Paused and completed uploads keep their existing snapshots.

The verified upload supplies the session and the action order. The store, database and handler are covered by Go integration tests. Running the SQLite example requires Go with CGO enabled and a C compiler.

```sh
dir=$(mktemp -d)
go run ./examples/upload/durable/demo prepare "$dir"
go run ./examples/upload/durable/demo drain "$dir"
go run ./examples/upload/durable/demo drain "$dir"  # empty queue
go test -count=1 -run '^TestCrashRecovery$' -v ./examples/upload/durable
```

Run `go test -count=1 -run '^TestDeadlineRecovery$' -v ./examples/upload/durable` for the fake-clock timer cases. They cover a ten-minute outage, crashes inside and after the retry transaction, an acknowledgement just before expiry, and a timeout from an old attempt arriving after resume.

The outbox test kills a worker after the last outbox insert while the transaction is still open, after the transaction commits, and after the receiver records Commit while its acknowledgement is still pending. Each case starts a fresh worker and checks the ordered receipts. In the last case the same Commit ID is delivered twice and the receiver records one logical effect.
