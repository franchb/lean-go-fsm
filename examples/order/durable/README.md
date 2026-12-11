# Recovering order payments

An order starts in `Created`. Paying emits `Charge` and moves it to `Paid`. Cancelling a paid order emits `Refund` and moves it to `Refunding`. The Go adapter saves the new order state and the actions returned by the generated machine in the same SQLite transaction. Each queued action captures the order total in US cents. [Order model](../source/Order.lean) · [Adapter](store.go)

Open the store with `durable.Open(path, sqliteoutbox.Options{})`. Call `Create(ctx, orderID, cents)` once, then `Apply(ctx, orderID, expectedVersion, event)` for each event. The initial version is zero. After restart, `Load(ctx, orderID)` returns the committed state, version, and amount. A worker can use `store.Outbox.DeliverAny` without knowing the pending order IDs.

Use `ApplyOnce(ctx, orderID, commandID, expectedVersion, event)` for a retried client request. It returns the committed version even if a later command has advanced the order. The receipt and each ordered effect are saved with the snapshot. The model contract covers atomic commit, identical retries, input collisions, reuse across instances and failed saves. Go consumer tests race two payment requests, recover a deployment approval after worker exit, and count receiver attempts separately from persisted intents. [Receipt contract](../proof/CommandReceiptContract.lean) · [Consumer tests](../../../tests/consumer/command_receipts_test.go)

Pass the complete delivery key to the processor, scoped to this order database. The key consists of `ID.InstanceID`, `ID.Version`, and `ID.Index`. A worker that exits after the processor accepts a charge leaves the charge at the head of the queue. At lease expiry another worker can retry it with the same key and captured amount. Acknowledging the charge makes the refund eligible. The processor must apply a given key idempotently. [Restart test](checkout_test.go)

The Lean proofs cover the model's transition and action order. Go integration tests cover SQLite persistence, rollback, delivery and the example payment processor. [Order proofs](../proof/OrderProofs.lean) · [Rollback test](rollback_test.go)
