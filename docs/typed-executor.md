# Save named arguments for later delivery

An upload can move on to part 2 before a notification for part 1 reaches
the provider. Capture the original part and attempt together when staging
the decision. The [upload declaration](../tests/typed-executor/cmd/main.go)
uses `gotable.TupleChart` with two unsigned fields, `part` and `attempt`.

```go
Bindings: []gotable.TupleBinding[string]{
    {Action: "record", Phase: gotable.Transactional, Source: gotable.CaptureBefore},
    {Action: "notify", Phase: gotable.AfterCommit, Source: gotable.CaptureInput},
    {Action: "audit", Phase: gotable.AfterCommit, Source: gotable.CaptureBefore},
    {Action: "archive", Phase: gotable.AfterCommit, Source: gotable.CaptureAfter},
},
```

Each binding selects all the named fields of the input, original state or
successor state. Bind every action once. The row determines call order and
repetitions. Leave `Bindings` empty to use the original named API. Upgrades
must preserve each existing binding's source and phase.

Generate the machine from `chart.Table()`. Use `chart.WriteNamed` on the
same declaration to generate the companion, passing the machine's Go import
path. The companion's handler methods take a value of type `Fields`, for
example `Notify(context.Context, upload.Fields) error`.

## Stage and deliver

Inside the application transaction, read the state and stage the command.

```go
decision, pending, err := upload.Stage(ctx, workflowID, commandID,
    state, upload.Queue{Part: 1, Attempt: 2}, local)
```

Roll back on error or when `decision.Handled` is false. Otherwise persist
`decision.State` and the entire `upload.EffectPlan` with the local changes.
The plan includes the original state and event IDs, the machine's effect
plan and one copy of the arguments per external occurrence.

After confirming the commit, load the saved plan and deliver one occurrence.

```go
next, err := pending.DeliverNext(ctx, func(key machine.DeliveryKey) upload.ExternalHandlers {
    return provider.ForKey(key)
})
```

Persist `next` on success using a conditional update against the prior
cursor. Stop when `next.Plan.Next == len(next.Plan.Actions)`. A failed
delivery can be retried with the same key. The provider must deduplicate
that key if repeats matter.

`DeliverNext` validates every action and payload against the saved dispatch
before binding the provider. It never reads the current upload state.
Protect the stored record against replacement. Consistency checks alone
cannot detect a coordinated change of the dispatch and its arguments.

For upgrades, run `Validate` on the complete old and replacement records
with their respective companions. For [UpgradeWithPlans](executor.md#upgrade-while-deliveries-are-pending)
convert each inner plan with `gotable.EffectPlan(pending.Plan)` and supply
the canonical bytes of every `pending.Arguments[i]`, including any other
application context needed for delivery. Keep field order and capture
sources stable.

## Check the example

Run `bash tests/typed-executor/verify.sh`. The Lean contract compares the
captured field names and values with the declared sources and checks that
later staging preserves previously queued occurrences. The [Go tests](../tests/typed-executor/upload_test.go)
exercise serialization, handler calls, retry keys and rejection of swapped
fields before provider invocation.
