# Compensating a failed checkout

Use an immediate SQLite transaction, such as `sqliteoutbox.Queue.Transaction`. Call `Install` when opening the database and `Start` with a fresh run ID. Persist `Confirm` with each confirmed success, including the key, undo kind and arguments. A timeout leaves the outcome uncertain. Reconcile with the external service before recording a success or declaring failure.

Call `Finish` with success on completion, or failure to freeze the reverse order. Read `Next`, commit, then perform that compensation with the pair (run, key) as its idempotency key. After success, save `Ack` in a new transaction. A crash before Ack can repeat the external call. The destination must deduplicate it. Keep run IDs and keys unique and retain the rows through the retry window.

The [Lean contract](../examples/checkout/proof/Saga.lean) covers rollback given a distinct list of confirmed keys. The [Go test](../tests/consumer/saga_test.go) exercises a restart during refund, duplicate and out-of-order acknowledgements, failed saves and a successful checkout.
