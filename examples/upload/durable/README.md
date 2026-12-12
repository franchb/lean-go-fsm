# Delivering upload actions with SQLite

The model captures each effect’s part and attempt when the input arrives. Pausing attempt 7 queues `CancelTimer(7)`. Resuming as attempt 8 queues `ArmTimer(8)`. A restarted worker reads both payloads in order. [Subprocess restart test](effects_restart_test.go)

The upload adapter uses the [shared SQLite outbox](../../../sqliteoutbox). Alpha.21 databases retain their pending rows, lease and park tokens, and public upload action IDs.

The store puts a versioned upload snapshot and its ordered actions in one SQLite transaction. Load the session and pass its version to `Apply`. If two callers submit against the same version, one succeeds and the other receives `ErrConflict`. After a lost response, reload the snapshot to reconcile the command.

Call `DeliverNext` until it reports an empty queue. Each delivery includes the saved part and attempt, plus an ID made from the upload ID, transition version and action index. On failure the oldest action remains pending. A receiving system must record the ID and apply the logical effect atomically to make repeated deliveries harmless.

### Retry a command after a lost response

Pass a stable command ID to `ApplyOnce(ctx, uploadID, commandID, expectedVersion, input)` when a request can be redelivered. It returns the committed transition version. The receipt, snapshot, deadlines and outbox writes share one SQLite transaction. An identical retry returns the original version, even after other commands advance the upload. Two workers submitting the same command concurrently receive the same version.

Use a fresh ID for each distinct command within an upload. Reusing an ID with different input returns `ErrCommandReuse`. A new ID with a stale expected version returns `ErrConflict` and can be retried. The store retains receipts for the life of the upload. Existing databases gain an empty receipt table on open. Receipt tracking starts with commands submitted through `ApplyOnce`.

The [lost-response test](commands_restart_test.go) kills the submitting worker after commit, advances the upload and retries the original command after restart.

### Upgrade a worker with pending effects

Alpha.13 and alpha.14 wrote unwrapped JSON objects such as `{"Part":42,"Attempt":7}`. The worker treats these as payload version 1. New writes use version 2, for example `[2,{"part":42,"attempt_id":8}]`. Both decoders recover the original arguments. Reading a legacy row requires no database rewrite, and the payload version is independent of the transition version in the delivery ID.

If the first pending row uses an unknown version, `DeliverNext` returns `false` and a wrapped `*effectpayload.UnknownVersionError`. The handler receives nothing and later actions for the same upload wait behind that row. Resume delivery with a worker that understands the version. An alpha.14 worker also stops safely when it encounters a new array payload. Run `bash tests/upgrade/outbox.sh` to exercise the upgrade and rollback using the released alpha.14 worker.

### Deliver effects for independent uploads

`DeliverNext` takes a lease on the oldest action for one upload and commits before invoking the handler. While upload A waits on a network call, another worker can commit `ApplyOnce` and deliver for upload B. Later actions for A wait for acknowledgement of its head. Use `errors.Is(err, durable.ErrDeliveryInFlight)` to recognize a leased head and schedule a retry. An empty queue returns `(false, nil)`.

Set `Options.DeliveryLease` to cover the expected handler duration. It defaults to one minute. Workers use `Options.Now` to compare persisted expiry times and should agree on wall time. At expiry a worker can reclaim the action with the same `ActionID`. If the handler succeeds after its claim expires or is replaced, `DeliverNext` returns false and an error matching `durable.ErrStaleClaim`. A handler error releases a current claim for retry when the release commits. After a crash, expiry enables recovery.

Lease expiry allows a retry while an earlier external call is still running. Use the stable action ID at the destination to make repeated effects harmless. The [two-worker test](lease_test.go) blocks a handler, advances a fake clock and checks acknowledgement order across distinct connections to one database.

On upgrade, stop alpha.16 and earlier delivery workers before starting alpha.17 delivery on the same database. Older workers ignore leases. Opening the database adds the claim table and preserves queued payloads and their IDs.

### Renew a lease while a handler is making progress

A multipart transfer can take longer than one delivery lease. Call `durable.Renew(ctx)` after an observed progress milestone, using the context passed to the `DeliverNext` or `DeliverAny` handler or a child of that context. Handle the returned error before continuing. A transfer loop can renew after a chunk finishes.

```go
if err := durable.Renew(ctx); err != nil {
	return err
}
```

Renew before the current deadline. A successful call gives the attempt at least one configured `DeliveryLease` interval from the store’s current clock. A clock adjustment cannot shorten the saved deadline. The action ID and payload stay with the original delivery, and other uploads can progress while it is running. If renewal stops, another worker can reclaim the head at the saved deadline. Destinations still need to tolerate duplicate effects.

An expired or replaced attempt returns `ErrStaleClaim`. Passing a context outside the handler’s context tree, or retaining its context after the handler returns, also yields `ErrStaleClaim`. The [fake-clock tests](renewal_timeline_test.go) cover a 45-second renewal, B1 at 60 seconds, and both acknowledgement at 90 seconds and reclaim at 105 seconds.

### Discover pending effects after restart

A worker can open the SQLite database and call `DeliverAny(ctx, handle)` to find the next effect across all uploads. The callback receives the saved upload ID, transition version, action index, and payload. The demo’s `drain` command uses this API.

Each call acknowledges at most one effect. If every upload with pending work has a leased head, it returns `(false, ErrDeliveryInFlight)`. Poll again later. An empty outbox returns `(false, nil)`. An unreadable payload holds up its own upload. Discovery can still deliver another upload’s readable head, then reports the decode error when no readable head is available. Each upload retains its own emission order. Use the delivery ID for receiver deduplication on retries.

The [fresh-worker test](discovery_test.go) opens a second store with only the database location and clock, discovers B while A’s first effect is leased, and recovers A in order at expiry.

### Retry an effect after a destination throttles delivery

Return `durable.RetryAfter(30 * time.Second)` from a `DeliverNext` or `DeliverAny` handler when the destination asks you to wait. The store measures the delay when the handler returns and atomically replaces its current lease with a persisted UTC deadline. The call returns `false` and a `*durable.DeliveryDeferredError` on commit. Read its `RetryAt` field with `errors.As`. Wrapping the request with `fmt.Errorf("destination throttled: %w", durable.RetryAfter(delay))` also works. Ordinary handler errors and nonpositive delays release the action for immediate retry.

After a handler requests a delay, call `DeliverAny` again to find work for other uploads. A poll that finds only deferred heads returns the earliest deadline without invoking the handler. If a live lease also remains, poll again on `ErrDeliveryInFlight` since its owner may finish sooner. The named API reports the deadline for its own upload. At the exact deadline either API can reclaim the same action ID and payload. Only the current lease holder can schedule a retry. A late request from an expired or replaced worker returns `ErrStaleClaim`.

The [restart and stale-worker tests](retry_restart_test.go) check delivery order and deadline persistence. Alpha.17 and alpha.18 delivery workers honor the same stored expiry and report it as an in-flight lease until it is due.

### Park a failed delivery until repair

When a destination requires operator intervention, return `durable.Park("endpoint credential rejected")` from the handler for `DeliverNext` or `DeliverAny`. The reason must contain non-whitespace text. A successful park returns `(false, durable.ErrDeliveryParked)`. It holds that action and its successors across restarts until requeue. Keep polling `DeliverAny` to process other uploads. If only parked heads remain, polling reports `ErrDeliveryParked` without invoking the handler. When live leases or retry deadlines also remain, the worker reports those first.

Use `store.ListParked(ctx)` to inspect each held action's ID, kind, original wire payload, reason, and `ParkID`. After repairing the destination, pass the selected row's identifiers to `store.Requeue(ctx, row.ID, row.ParkID)`. The next worker retries the original effect in place. A duplicate requeue or an inspection from a previous park returns `ErrStalePark`. Only the current lease holder may acknowledge or park an effect. Late attempts return `ErrStaleClaim`.

Opening an alpha.19 database adds a nullable reason to existing claims. Alpha.19 workers see a parked action as in flight. The [recovery tests](park_restart_test.go) exercise inspection after restart, delivery order after repair, and expired workers trying to acknowledge or park a replacement's delivery.

### Timer behavior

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

### Recover a refusal

Call `ApplyOnce` with a stable command ID and use `LookupCommand(ctx, uploadID, commandID)` to read the original version, outcome and public `Reason`. Acknowledgement 9 can be refused as `future-ack` during attempt 8. A new ID can succeed during attempt 9 while the original ID still returns `future-ack`. Other codes are `unavailable`, `nonfresh-sent`, `nonfresh-resume`, `wrong-part`, `stale-ack` and `wrong-timeout`. An empty code means no reason was recorded. Older version-only rows retain outcome `unknown`.

The [receipt contract](../proof/UploadReceipts.lean) covers the original reason, ordinary successor and ordered effects, and retry after any finite command history. The [Go consumer](../../../tests/consumer/durable_reasons_test.go) tests the string mapping and SQLite restart.
