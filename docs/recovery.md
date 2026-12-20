# Test a handler that owns its storage

The [standalone consumer](../tests/consumer/recovery) uses SQLite directly.
The `fsmtest` checks require only the Go standard library.

## Two writers with the same revision

The [order test](../tests/consumer/recovery/revision_test.go) captures one
revision of an open order. Both commands can change that state. The second
call must report a stale revision, even if it would now be refused.

| First commit | Local actions after both calls | Retry of loser after refresh |
| --- | --- | --- |
| Pay | charge | Cancel refunds the payment. |
| Cancel | cancel | Pay is refused without a new write. |

Call `fsmtest.CheckRevisions(initial, pair, fresh)` with the initial
observation and two `RevisionCommand` values. For each command, supply the
reply and cumulative observation if it wins, and the expected decision,
commit flag and cumulative observation if it loses and retries. A stored
refusal can be a commit even when it leaves state and actions unchanged.

Return a fresh `RevisionAdapter[R]` for each order and for a third,
concurrent run. Use an immutable, comparable revision token. A string can
represent opaque bytes. The check only compares tokens for equality.
Each commit must change the token. The observer reads the ordered IDs of
committed commands and the cumulative local action log, including setup.
Use independent durable records for these observations.

`Send` must support two callers and pass through the supplied revision.
Disable automatic retries. Return `RevisionReply{Stale: true}` for a stale
write, `Handled: false` for a refusal, and a Go error for a transport or
storage failure.

After reopening the same store, retrying the winner's original ID, event
and old token must return its saved reply under the default
`fsmtest.ReceiptFirst` policy. Select `fsmtest.RevisionFirst` on the
adapter if the handler checks the token first and reports stale. Neither
retry may change storage. The loser still sees a conflict until the check
refreshes its revision. The separate `RestartAndRetry` mode is unchanged.

These Go tests sample schedules and check what the adapter exposes.
They do not prove that every interleaving is safe. The consumer includes
handlers that ignore a revision, leak an effect, report a refusal for a
conflict or use the wrong policy.

```sh
go test -race -count=1 ./fsmtest
go -C tests/consumer test -race -count=1 ./recovery
```

## Interrupt a command at a durable boundary

Use `fsmtest.CheckRecovery` with one `RecoveryCase` and a fresh
`RecoveryAdapter` per interruption. The [cancellation test](../tests/consumer/recovery/cancellation_test.go)
starts at revision 7. A successful local cancellation advances it to 8.
These are the observations for a worker killed before the caller gets a reply.

| Point | State on reopening | Local actions | Provider attempts on reopening | Attempts after retry |
| --- | --- | --- | --- | --- |
| `BeforeCommit` | Active at 7 | None | 0 | 1 |
| `AfterCommit` | Cancelled at 8 | Cancel | 0 | 1 |
| `AfterDelivery` | Cancelled at 8 | Cancel | 1 | 2 |

In each case the retry finishes at revision 8 with one local cancellation
and no pending delivery. At revision 8 the old token conflicts. The
consumer refreshes it before continuing with the original command ID.

- `Interrupt` stops the handler and reports the **actual** command ID and
  point reached. Pause before commit after staging writes, after commit
  before delivery, or after delivery before acknowledging it locally.
- Report the caller's observed `ClientOutcome` separately. Use a symbolic
  `Reply` for a business decision and a `Failure` for a timeout or lost
  response. Return a Go error if the test itself cannot run.
- `Restart` reopens the same records. Disable background delivery until
  `Observe` has read them. Record local actions in durable history that
  survives acknowledgement. Count provider attempts independently, even
  if the provider deduplicates calls.
- `Retry` resubmits the original command. The check compares its reply and
  the final state, details, actions and attempts to the declared values.

The [consumer's worker](../tests/consumer/recovery/worker_test.go) signals
the boundary over a pipe and blocks there. The test kills the process and
reopens the SQLite files. Consumer callbacks that only return an error can
test a failure response, but cannot establish what survives a process
crash. These checks do not guarantee exactly-once delivery.

## Recover a command split across two commits

Use `fsmtest.NamedPoint("inventory-held")` for an application checkpoint.
In the [reservation test](../tests/consumer/recovery/reservation_test.go),
one transaction debits inventory and records the operation ID. A later
commit writes the customer receipt in the same SQLite file.

| Observation | Available | Hold IDs | Receipt IDs | Caller |
| --- | --- | --- | --- | --- |
| Initial | 2 | None | None | No command yet |
| Reopened at the named point | 1 | A | None | No reply |
| After retrying A | 1 | A | A | Reserved |
| After reopening and retrying A again | 1 | A | A | Reserved |

Declare the allowed intermediate state in `RecoveryCase.Reopened`. Include
the actual capacity and both sets of IDs in `RecoveryObservation.Details`.
A unique hold row alone would hide a second debit.

The worker sends any caller reply over the pipe before it announces the
checkpoint and blocks the receipt write. A premature success therefore
fails even if the local hold is correct. Return an empty
`Interruption.Point` if the handler exits without pausing. The runner
rejects missing checkpoints and signals for a different command or point.
The test also injects a lost hold and a repeated debit.
