# Recovering order payments

An order starts in `Created`. Paying emits `Charge` and moves it to `Paid`. Cancelling a paid order emits `Refund` and moves it to `Refunding`. The Go adapter saves the new order state and the actions returned by the generated machine in the same SQLite transaction. Each queued action captures the order total in US cents. [Order model](../source/Order.lean) · [Adapter](store.go)

Open the store with `durable.Open(path, sqliteoutbox.Options{})`. Call `Create(ctx, orderID, cents)` once, then `Apply(ctx, orderID, expectedVersion, event)` for each event. The initial version is zero. After restart, `Load(ctx, orderID)` returns the committed state, version, and amount. A worker can use `store.Outbox.DeliverAny` without knowing the pending order IDs.

Use `ApplyOnce(ctx, orderID, commandID, expectedVersion, event)` for a retried client request. It returns the committed version even if a later command has advanced the order. The receipt and each ordered effect are saved with the snapshot. The model contract covers atomic commit, identical retries, input collisions, reuse across instances and failed saves. Go consumer tests race two payment requests, recover a deployment approval after worker exit, and count receiver attempts separately from persisted intents. [Receipt contract](../proof/CommandReceiptContract.lean) · [Consumer tests](../../../tests/consumer/command_receipts_test.go)

After an HTTP 202 from `Admit`, call `store.LookupCommand(ctx, orderID, commandID)`. A missing ID returns `found == false`. A pending command has its admission sequence. When `ConsumeNext` commits, the receipt has the committed version and records `OutcomeAccepted` or `OutcomeRefused` according to `order.Enabled` in the pre-state. Either decision advances the version once. Polling and retrying after restart return the saved decision even after further order transitions.

A historical receipt retains its version and has `OutcomeUnknown`. Synchronous receipts from `ApplyOnce` have sequence zero until registered by `Admit`. The Lean contract proves the modeled receipt's decision, successor and ordered intents agree with the Order machine, that later operations preserve the receipt, and that a failed transaction preserves the mailbox. The Go consumer tests exercise the SQLite migration and both shipping histories. [Order outcome contract](../proof/OrderOutcomes.lean) · [Go consumer tests](../../../tests/consumer/command_outcomes_test.go)

Pass the complete delivery key to the processor, scoped to this order database. The key consists of `ID.InstanceID`, `ID.Version`, and `ID.Index`. A worker that exits after the processor accepts a charge leaves the charge at the head of the queue. At lease expiry another worker can retry it with the same key and captured amount. Acknowledging the charge makes the refund eligible. The processor must apply a given key idempotently. [Restart test](checkout_test.go)

The Lean proofs cover the model's transition and action order. Go integration tests cover SQLite persistence, rollback, delivery and the example payment processor. [Order proofs](../proof/OrderProofs.lean) · [Rollback test](rollback_test.go)

Workers can also resume incoming commands using only the database path. Call `Store.ConsumeAny(ctx)` until it returns an empty result. Each transaction discovers an order and consumes its oldest pending command. If the transaction fails, its command remains pending. After dispatch, `Outbox.DeliverAny` processes the committed effect intents.

### Upgrade with pending work

After retiring alpha.25 writers, call `Store.Upgrade(ctx, id)` once per order. This validates all queued event names and moves the generated control snapshot into a schema 2 envelope with its amount. Readers accept both formats and subsequent transitions preserve the selected format. An unsupported command or failed transaction leaves the original snapshot intact. An old binary cannot read schema 2.

The migration changes only the snapshot column. The [Lean model](../proof/OrderUpgrade.lean) compares every finite schedule of command dispatch and deadline delivery. The [consumer test](../../../tests/consumer/order_upgrade_test.go) checks the persisted FIFO, receipts, pending effects and two original timer tokens at the same due tick.

### Replay and repair an order

`Replay(ctx, id)` returns a checkpoint plus its folded event history and the ordered historical intents. New orders start at version zero. Existing orders start at their first journal-enabled open. All writers must journal from that point. Direct writes, queued commands and refusals each append one event per committed version. A matching retry appends nothing.

`Recover(ctx, id)` repairs only the control blob and writes schema 2. It requires an intact version, amount, trusted checkpoint and complete journal. It leaves command receipts and delivery records untouched. Never deliver historical intents. A delivered charge appears in the audit history but stays acknowledged. The journal checks versions, event names, schema and decisions. Protect it against tampering and back up the whole database.

[Lean replay contract](../proof/OrderJournal.lean) · [Go recovery test](../../../tests/consumer/order_journal_test.go)
