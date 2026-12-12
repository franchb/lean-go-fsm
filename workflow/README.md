# One Go handler for two SQL stores

Use `workflow.SQLite(ctx, path)` with a dedicated file or `workflow.Postgres(ctx, db)` with a dedicated PostgreSQL schema and a database/sql driver. Call `Close` on the returned store. SQLite requires cgo. PostgreSQL takes ownership of the supplied database on success.

1. Call `Create(ctx, run, initial, startup...)` once per fresh run. Supply non-nil opaque snapshot and effect bytes. Use valid UTF-8 without NUL for text fields.
2. Use `Admit(ctx, run, id, input)` to persist a FIFO slot. Reuse an ID only for identical input. Check `Committed` before interpreting `Accepted` or `Reason` in an admission or `Lookup` result.
3. A worker calls `ConsumeAny(ctx, step)`. The deterministic function receives the committed snapshot and input and returns a Decision. Persist a new snapshot on a refusal too. Leave external calls to effect handlers. A failed commit can repeat the callback. Read the latest version and bytes with `Load(ctx, run)`.
4. Call `ClaimNext(ctx, duration)`, deliver using the stable (run, version, index) key, then call `Ack(ctx, claim)` on the issuing store. An expired worker may lose the acknowledgement even after successful delivery. The recipient must deduplicate. A false claim means no available head right now.

A successful consume saves one receipt, advances one version and appends actions in order. SQLite serializes writers and can return ErrBusy after the busy timeout. PostgreSQL skips locked runs and reports ErrBusy if pending commands remain but it cannot select one. A false consume without error means the worker saw no work. Cross-run schedules may differ.

The [Lean contract](../examples/connection/proof/Portable.lean) relates the two commit models for any deterministic step, including rollback and lease validity. The [separate module](../tests/postgres/portable_test.go) tests real locks, rollback, restart, reason codes, lease expiry and stale acknowledgements. Run `bash tests/postgres/verify.sh` with PostgreSQL tools installed.

## Versioned command replies

Define a `workflow.Contract[C, R]` using concrete JSON types with deterministic round trips. Name the wire schema, validate every input and provide a pure handler. Store `api.Command(cmd)` as the exact input to Admit. Workers pass `api.Step` to ConsumeAny. On restart, call `api.Response(receipt)` on the receipt from Admit or Lookup. Both accepted and refused replies come from the first commit. A pending or legacy version-only receipt returns an error.

The [upload/v1 contract](../examples/upload/durable/replies.go) stores the pre-dispatch attempt, public reason and resulting state. A stale acknowledgement at attempt 8 still reports 8 after a successful resume to 9. Timer actions are intents for the application's worker. The [cross-driver test](../tests/postgres/replies_test.go) checks byte identity, conflict handling, rollback and effect counts.

Opening a store adds a reply text column with an empty default. Use keyed literals for Receipt, Decision, CommandDecision and Admission. Keep old schema decoders while their receipts or pending commands exist. Choose JSON representations that preserve identity, including unsigned integer widths. The Go codec rejects noncanonical encodings. Lean checks the typed upload result and the first-write ledger, assuming correct input identity and restoration of committed data.
