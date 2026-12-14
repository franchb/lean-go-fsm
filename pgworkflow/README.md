# Persistent PostgreSQL workflows

Pass a `*sql.DB` with a PostgreSQL driver. The library uses the current schema. Use a dedicated schema per model and keep run IDs unique. Install once with `Install`. Call `Create` with an encoded initial snapshot and any startup effects. Use non-nil byte slices for snapshots and effect payloads.

1. Call `Admit` with a run ID, command ID and stable encoding of the full input. `Lookup` reports a pending or committed receipt. A matching retry returns the original receipt. Reusing the ID for another input fails.
2. Call `ConsumeAny` with a pure function that decodes a snapshot and returns the next snapshot, decision, optional refusal reason and ordered intents. It can run again after rollback. Workers lock a run before loading its FIFO head. Back off on `ErrBusy`. Eligible runs rotate by [durable ticket](../workflow/README.md#fair-command-scheduling). Concurrent selection skips locked runs and has no strict service bound.
3. Use `ClaimNext` to lease an effect. An outstanding lease blocks later effects of that run. Deduplicate externally on (run, version, index) and call `Ack` with the live claim. A crash before acknowledgement can repeat delivery. Keep handlers within the lease or allow a subsequent worker to reclaim it.

The [Lean contract](../examples/connection/proof/Transactional.lean) compares a modeled successful row lock and commit with the reference FIFO step for the connection machine. It checks isolation, rollback and acknowledgement eligibility. SQL isolation and the Go driver are tested separately.

Run `bash tests/postgres/verify.sh` as a non-root user with local PostgreSQL server tools. Set `PG_BINDIR` if needed. The script creates a disposable cluster with a private Unix socket. Its [separate Go module](../tests/postgres/postgres_test.go) compares PostgreSQL and SQLite across restart, retries, lock contention, failed writes and expired leases.

For a backend-independent handler and worker API see [workflow](../workflow/README.md).
