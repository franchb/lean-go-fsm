# Changelog

All releases so far are alpha prereleases. Dates are the UTC dates of the
tagged commits. Each entry gives the opening sentence of the GitHub release
notes and links to them. Generated packages, IR, validation reports and proof
evidence are tied to the version that produced them; pair the CLI and examples
from the same tag or commit.

## v0.1.0-alpha.39 (2026-12-30)

Go services can now retain every pending executor plan in SQL, record authorized final rejections and recover monitors from a workflow’s receipt history. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.39)

- The [SQL executor store](docs/executor-store.md) runs local writes in the same transaction as each decision and preserves delivery order across revisions. A [final rejection](docs/checkpoint.md#record-a-final-rejection) can close a disabled operation without creating a decision revision.
- [Monitor catch-up](docs/executor.md#catch-up-a-strict-stream-in-bounded-pages) checks bounded pages and binds checkpoints to a workflow. [Guarded handlers](tests/guard-payload) can project arguments from different sources. [Guarded timers](tests/guard-timers) survive restart and reject stale callbacks.
- [Reusable children](tests/child-executor) can share an executor with their caller. [Lifecycle fixtures](tests/chart-executor) check initial entry and restore in addition to commands.
- Regenerate executor contracts and packages together. Use keyed literals for `GuardedChart` and `Subchart`. Upgrade all SQL writers before enabling terminal rejection.


## v0.1.0-alpha.38 (2026-12-28)

Go consumers can now confirm source records from durable command receipts, transfer checkpoint ownership in SQL and verify redelivered monitor revisions. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.38)

- [Source readers](docs/checkpoint.md) can reconcile a fresh ticket against a committed command after restart. [SQL ownership](checkpoint/sqlstore) reserves attempts and fences stale cursor writes in SQLite and PostgreSQL.
- [Strict monitor replay](docs/executor.md#verify-redeliveries-against-retained-receipts) checks covered decisions. [Typed commands](docs/typed-executor.md#reconcile-a-typed-command) recover their original receipt without staging a second plan.
- [Guarded chart executors](tests/guard-executor) preserve refusal and parent fallback. [Internal moves](tests/internal-moves) retain the handling composite. The [Stateless review example](tests/stateless/signature_fixtures_test.go) replays guard fixtures for typed triggers.
- Regenerate executor proof contracts and Go packages together. Use keyed Go literals when constructing `gotable.Handler` or `gotable.GuardedChart` to accommodate new fields.


## v0.1.0-alpha.37 (2026-12-28)

Go readers can checkpoint a confirmed source prefix, and flat Lean machines can add typed executors while keeping their membership API. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.37)

- [Source checkpoints](docs/checkpoint.md) distinguish proposals from confirmed saves. A lost reply blocks progress until authoritative readback. Applications must preserve attempt numbers across restarts.
- [Flat executor membership](docs/executor.md#keep-membership-on-a-flat-machine) retains `Node` and `InState` without requiring transactional chart startup.
- [Add an executor to a Lean FSM](docs/executor.md#start-from-a-lean-fsm) with `add-executor` and a phase file. The [revocation example](tests/lean-executor) checks eight domain claims alongside 15 executor claims.

## v0.1.0-alpha.36 (2026-12-27)

Go services can now stage external calls alongside a state change, reconcile uncertain commits by command ID and resume delivery from the first unacknowledged call. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.36)

- The [executor](docs/executor.md) supports local transactions, confirmed monitor revisions, pending plan upgrade checks and [chart lifecycle actions](tests/chart-executor). Providers must deduplicate repeated attempts by occurrence key.
- The [reservation consumer](tests/outcomes/executor_test.go) checks v4 business replies alongside actual handler calls. The [typed upload](docs/typed-executor.md) captures named arguments before the workflow moves on.
- Reimport executor declarations generated between alpha.35 and this release to include the new proof contracts.

## v0.1.0-alpha.35 (2026-12-26)

Go services can now check business replies at runtime, trigger rules by result and recover newly added monitor flags when old checkpoints determine them. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.35)

- [Reservation examples](tests/outcomes) exercise v2 monitor fixtures, qualifying replies and ambiguous checkpoint histories. Supply the actual result for handled commands on outcome tables.
- [Go chart examples](tests/rules) cover reachable parallel configurations, guard explanations and child timers scoped to an invocation. [Stateless imports](tests/stateless/signatures.go) support per-trigger byte and Boolean parameters.
- The release also includes the [offline preflight](docs/generation-options.md), [opaque values](docs/opaque.md), [TLC replay](docs/tlc.md) and [Protobuf mappings](docs/protobuf.md).

## v0.1.0-alpha.34 (2026-12-20)

Go services can now check named tuple upgrades, dispatch named inputs, migrate progress checkpoints and test every reachable combination of control and monitor memory. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.34)

- [Go chart declarations](README.md#start-from-a-typed-go-table) support hierarchical data guards and reusable child charts with named ports. [Stateless internal transitions](tests/stateless/heartbeat.go) preserve the active leaf and emit their own notifications.
- Tuple field changes now fail compatibility checks unless the declaration is explicitly normalized to the old order. Keep prior monitor documents, trusted snapshots and stream positions. Fixture exploration has an explicit limit.
- The release also includes the [business outcomes](docs/business-outcomes.md) and [control properties](docs/control-properties.md) merged during this cycle.

## v0.1.0-alpha.33 (2026-12-20)

Go services can now migrate safety checkpoints, track pending progress and reuse request slots across restarts. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.33)

- [Go declarations](README.md#start-from-a-typed-go-table) add joint field guards and one-shot chart timers. [The order example](tests/rules/migration_test.go) checks a compatible deployment at every checkpoint.
- The importers now handle [trigger-specific Stateless notifications](tests/stateless/lifecycle.go) and [asynchronous Looplab leave callbacks](tests/looplab/async.go).
- Keep the original monitor document, preserve the latest generation counters and use trusted storage. New rule memory requires replay. Progress budgets count handled steps. The asynchronous importer supports unconditional leave callbacks in veto-free factories.

## v0.1.0-alpha.32 (2026-12-15)

Go developers can now check recurring orders, finite data guards, correlated requests and parallel regions, then monitor a running handler and resume checks after a restart. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.32)

- [Roadmap #167](https://github.com/franchb/lean-go-fsm/issues/167) adds scoped rules, consumable permissions, recurring progress, typed data guards, request IDs, parallel regions and generated safety monitors.
- [Try the Go examples](tests/rules). Pair the CLI and library from the same tag. Use keyed literals. Property groups contain slices, so compare individual fields. Checkpoints bind to one declaration and need trusted storage.

## v0.1.0-alpha.31 (2026-12-15)

Go developers can now declare business rules and hierarchical machines in Go, obtain Lean 4 proofs for the modeled behavior and check upgrades against earlier rules. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.31)

- [Roadmap #159](https://github.com/franchb/lean-go-fsm/issues/159) adds safety rules, shortest counterexamples, coverage witnesses, action order and uniqueness, progress bounds, Go-native charts and upgrade checks.
- Use keyed literals and a matching CLI. Review the generated contracts and retain the effective table for the next upgrade. [Go declaration guide](README.md#start-from-a-typed-go-table)

## v0.1.0-alpha.30 (2026-12-15)

Go developers can now declare typed finite state machines in Go, generate Lean proof projects and test real handlers against typed fixtures. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.30)

- [Roadmap #151](https://github.com/franchb/lean-go-fsm/issues/151) adds typed conformance, workflow adapters, guard boundaries, typed restart and race tests, finite payload-aware diff, Stateless lifecycle notifications and Go declarations.
- Use keyed literals for typed adapters. Finite comparisons apply only to the supplied domain. See [Go-native generation](README.md#start-from-a-typed-go-table) and [typed testing](README.md#reuse-the-sdk-with-typed-handlers).

## v0.1.0-alpha.29 (2026-12-14)

Go workflows can now keep overdue timers moving under continuous traffic, bound command retries and safely compact or seal long-running instances. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.29)

- [Roadmap #143](https://github.com/franchb/lean-go-fsm/issues/143) adds FIFO reservations for due timers, state ownership, bounded retries, fair effect claims, verified compaction, terminal archival and conditional writes.
- Upgrade all writers together. A busy timer poll can reserve a position and return false. Use keyed literals and keep original history if needed before compaction. [Workflow guide](workflow/README.md)

## v0.1.0-alpha.28 (2026-12-14)

Go workers can now isolate failed commands, schedule durable timers, compensate cancelled runs, replay decisions and upgrade live snapshots on SQLite and PostgreSQL. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.28)

- [Workflow reliability roadmap](https://github.com/franchb/lean-go-fsm/issues/136) with versioned command adapters, fair scheduling and restart tests.
- Upgrade all writers together. Custom stores need `ListBlocked` and `RetryBlocked`. The journal retains full snapshots and command data. [Workflow guide](workflow/README.md)

## v0.1.0-alpha.27 (2026-12-12)

Go teams can now check their own handlers against complete Lean-checked fixtures, persist typed replies on SQLite or PostgreSQL and rehearse upgrades against saved workflow histories. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.27)

## v0.1.0-alpha.26 (2026-12-12)

Go services can now persist workflow commands in PostgreSQL, recover orders from committed events, and return the original refusal reason after a restart. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.26)

## v0.1.0-alpha.25 (2026-12-11)

Go services can admit commands before dispatch, recover pending work across instances, and retrieve the original accepted or refused outcome after a restart. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.25)

## v0.1.0-alpha.24 (2026-12-11)

Go services can now persist a typed command until an external decision arrives with `approvalhold.Hold[C]`. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.24)

## v0.1.0-alpha.23 (2026-12-10)

Go services can now test their own handlers against Lean-checked conformance fixtures, import supported looplab and qmuntal/stateless machines, and resume hierarchical workflows after restart. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.23)

- feat(fixtures): export Lean-checked conformance cases for Go handlers ([#67](https://github.com/franchb/lean-go-fsm/pull/67))
- feat(statechart): retain the connected parent during handshake retries ([#68](https://github.com/franchb/lean-go-fsm/pull/68))
- Prove typed upload snapshot migrations preserve future behavior ([#69](https://github.com/franchb/lean-go-fsm/pull/69))
- Import literal looplab Go tables with a Lean lookup proof ([#70](https://github.com/franchb/lean-go-fsm/pull/70))
- Serialize concurrent FSM commands with per-caller receipts ([#71](https://github.com/franchb/lean-go-fsm/pull/71))
- Settle final-child completion and automatic transitions before returning to Go ([#72](https://github.com/franchb/lean-go-fsm/pull/72))
- Defer incoming Go commands with verified bounded FIFO replay ([#73](https://github.com/franchb/lean-go-fsm/pull/73))
- Bind asynchronous child work to a state and a fresh attempt ([#74](https://github.com/franchb/lean-go-fsm/pull/74))
- Restore nested statechart leaves from deep history ([#75](https://github.com/franchb/lean-go-fsm/pull/75))
- Resolve competing transitions across rollout regions ([#76](https://github.com/franchb/lean-go-fsm/pull/76))
- Export Lean-checked typed conformance fixtures for Go handlers ([#78](https://github.com/franchb/lean-go-fsm/pull/78))
- Import and verify qmuntal/stateless hierarchies from Go ([#79](https://github.com/franchb/lean-go-fsm/pull/79))
- Prove and extract state-owned one-shot deadlines for Go workflows ([#80](https://github.com/franchb/lean-go-fsm/pull/80))
- Check finite guarded choices and prove branch selection for Go ([#81](https://github.com/franchb/lean-go-fsm/pull/81))
- Settle raised internal events in FIFO order within one Go dispatch ([#82](https://github.com/franchb/lean-go-fsm/pull/82))
- Compose reusable hierarchical subcharts through named ports ([#83](https://github.com/franchb/lean-go-fsm/pull/83))
- Explain rollout dispatch with checked exit conflicts and action origins ([#84](https://github.com/franchb/lean-go-fsm/pull/84))
- Explain typed upload rejections with checked reason codes ([#86](https://github.com/franchb/lean-go-fsm/pull/86))
- Import Stateless composite destinations through nested initial children ([#87](https://github.com/franchb/lean-go-fsm/pull/87))
- Let caller cancellation unwind an unhandled child chart ([#88](https://github.com/franchb/lean-go-fsm/pull/88))
- Complete a parallel parent after all regions finish ([#89](https://github.com/franchb/lean-go-fsm/pull/89))
- Restore recurring state-owned deadlines on their original cadence ([#90](https://github.com/franchb/lean-go-fsm/pull/90))
- feat(deploy): hold a transition until an external approval commits it ([#92](https://github.com/franchb/lean-go-fsm/pull/92))
- feat(runner): close a mailbox after a committed terminal state ([#93](https://github.com/franchb/lean-go-fsm/pull/93))

## v0.1.0-alpha.22 (2026-12-04)

Upload and order now use the same [SQLite outbox](https://github.com/franchb/lean-go-fsm/tree/v0.1.0-alpha.22/sqliteoutbox). [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.22)

## v0.1.0-alpha.21 (2026-12-04)

A handler can call `durable.Renew(ctx)` to extend its current delivery lease during long-running work. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.21)

## v0.1.0-alpha.20 (2026-12-04)

A handler can now return `durable.Park(reason)` to hold a failed effect until an operator repairs its destination. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.20)

## v0.1.0-alpha.19 (2026-12-04)

A Go delivery handler can now return `durable.RetryAfter(delay)` from either `DeliverNext` or `DeliverAny`. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.19)

## v0.1.0-alpha.18 (2026-12-04)

A restarted Go worker can call `Store.DeliverAny(ctx, handle)` to find and lease a pending effect using only the SQLite database. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.18)

## v0.1.0-alpha.17 (2026-12-04)

Durable upload workers can now deliver effects for independent uploads concurrently. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.17)

## v0.1.0-alpha.16 (2026-12-04)

A Go worker can now retry an incoming command after losing its response. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.16)

## v0.1.0-alpha.15 (2026-12-04)

Go workers can now drain effects queued by an earlier release after the arguments change shape. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.15)

## v0.1.0-alpha.14 (2026-12-04)

Go workers can consume typed effects whose arguments are captured by the Lean model. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.14)

## v0.1.0-alpha.13 (2026-12-04)

Go applications can replay the same concrete inputs through two machine versions from a saved snapshot. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.13)

## v0.1.0-alpha.12 (2026-12-04)

Use `lean-go-fsm diff --witness old.json new.json` to find a shortest shared event sequence that changes the state, ordered actions or handler availability. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.12)

## v0.1.0-alpha.11 (2026-12-04)

A controller can now give the rollout machine a single Pod observation that updates both container readiness and target health. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.11)

## v0.1.0-alpha.10 (2026-12-04)

A rollout controller can now react when its last readiness condition becomes true or its first condition goes false. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.10)

## v0.1.0-alpha.9 (2026-12-03)

Compose two independently driven finite machines in Lean and extract one ordinary Go package with one Step and one v1 control snapshot. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.9)

## v0.1.0-alpha.8 (2026-12-03)

Migrate v1 control snapshots after a reviewed, one-way state rename. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.8)

## v0.1.0-alpha.7 (2026-12-03)

Review a model upgrade before deploying it to services with saved workflows. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.7)

## v0.1.0-alpha.6 (2026-12-03)

Review a workflow or protocol before deploying it. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.6)

## v0.1.0-alpha.5 (2026-12-03)

The SQLite upload example now saves the absolute acknowledgement deadline and attempt ID in the same transaction as the upload snapshot. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.5)

## v0.1.0-alpha.4 (2026-12-03)

A runnable SQLite example demonstrates how to recover the verified upload's pending actions after a process crash. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.4)

## v0.1.0-alpha.3 (2026-12-02)

Go services can now inspect a machine before dispatch or immediately after restoring a snapshot. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.3)

## v0.1.0-alpha.2 (2026-12-02)

This release adds verified hierarchical state machines and typed inputs to lean-go-fsm. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.2)

## v0.1.0-alpha.1 (2026-12-02)

First tagged release of lean-go-fsm. [Release notes](https://github.com/franchb/lean-go-fsm/releases/tag/v0.1.0-alpha.1)
