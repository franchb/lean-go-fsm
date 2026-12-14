# Compensating a failed checkout

Use an immediate SQLite transaction, such as `sqliteoutbox.Queue.Transaction`. Call `Install` when opening the database and `Start` with a fresh run ID. Persist `Confirm` with each confirmed success, including the key, undo kind and arguments. A timeout leaves the outcome uncertain. Reconcile with the external service before recording a success or declaring failure.

Call `Finish` with success on completion, or failure to freeze the reverse order. Read `Next`, commit, then perform that compensation with the pair (run, key) as its idempotency key. After success, save `Ack` in a new transaction. A crash before Ack can repeat the external call. The destination must deduplicate it. Keep run IDs and keys unique and retain the rows through the retry window.

The [Lean contract](../examples/checkout/proof/Saga.lean) covers rollback given a distinct list of confirmed keys. The [Go test](../tests/consumer/saga_test.go) exercises a restart during refund, duplicate and out-of-order acknowledgements, failed saves and a successful checkout.

## Cancellation in portable workflows

For a serial handler on either workflow store, include `saga.Cancellation` in your snapshot. Record unique undo keys in `Confirmed` as operations succeed. When a cancel command commits, stop issuing new forward work. If one forward operation has an unknown outcome, set `Waiting` to its original key and its undo key.

- Wait for a matching definitive result before calling `Settle`. A timeout requires reconciliation. A late success adds its undo once.
- Issue the action from `Next` using a stable idempotency key. Check the result's delivery identity, then `Ack` the matching compensation key only on success.
- Persist each updated snapshot together with its emitted effects. Use `Complete` to distinguish a fully drained stack from a pending outcome.

The [checkout handler](../examples/checkout/service/model.go) demonstrates the phase guard and exact key checks. [Lean checks](../examples/checkout/proof/Cancellation.lean) the model's forward boundary, settlement and reverse order. [Go tests](../tests/postgres/cancellation_test.go) cover lost replies, cancellation retries and restart with both databases.
