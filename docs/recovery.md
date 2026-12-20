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
