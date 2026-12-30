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

## Capture guarded chart fields

A [guarded upload](../tests/guard-payload/cmd/main.go) may receive an
acknowledgment for part 2 while part 1 is active. The child guard misses.
The parent selects `review`, whose handler needs both numbers.

```go
gotable.GuardBinding[string]{
    Action: "review", Phase: gotable.AfterCommit,
    Arguments: []gotable.GuardArgument{
        {Name: "requested", Source: gotable.CaptureInput, Field: "part"},
        {Name: "active", Source: gotable.CaptureBefore, Field: "part"},
    },
}
```

Use `GuardedChart.Bindings` to declare a phase and at least one named
argument per action. Leave `Executor` unset because the bindings supply
the phases. Choose each argument from the triggering input, the complete
state read by the transaction, or the selected successor (`CaptureAfter`).
Generate the machine from `Flatten()` and its event companion with
`WriteNamed` on the same chart. The existing machine API handles startup.

The companion uses `Fields` for inputs and inspection. Handler methods
receive `Arguments`, a value containing the union of argument names. Only
the fields declared for that action are populated. For the example above,
`Review` receives `Arguments{Requested: 2, Active: 1}`. The companion's
`Stage` and `StageCommand` use the actual selected lifecycle, including
repeated actions. A child refusal stops fallback and produces no calls.

Store the entire typed plan. Its source identifies the full configuration,
including history. On delivery, validation recomputes the arguments from
that source and the saved event. Upgrades check the projection names,
order, fields and sources of existing bindings.

Run `bash tests/guard-payload/verify.sh`. The generated Lean claims compare
ordered payloads with the leaf-first interpreter and check that later
staging preserves saved keys and values. The [consumer](../tests/guard-payload/upload_test.go)
tests recovery after the upload advances, a lost cursor write, repeated
review calls and rejection of swapped arguments before delivery.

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

## Reconcile a typed command

Use `upload.StageCommand` when a retry might follow a lost commit response.
It accepts the same typed inputs as `Stage` and constructs the receipt bytes
from the declaration.

```go
q := upload.CommandRequest{
    Workflow: workflowID, Operation: commandID,
    Input: upload.Queue{Part: 1, Attempt: 2},
}
proposal, err := upload.StageCommand(ctx, q, evidence, state, revision+1, local)
```

Use [authoritative evidence](executor.md#reconcile-a-lost-commit-response)
from the same transaction. With `machine.CommandEvidence{CanStage: true}`,
a handled command returns a receipt and a typed plan. Save both with the
new state, revision and local changes, even for an empty plan. Roll back
on error or refusal. A refusal has neither receipt nor plan.

After a lost response, supply the committed receipt in `Recorded`. An exact
retry returns a copy of that receipt and a nil plan. It calls no handlers
and leaves the original arguments and delivery cursor alone. Keep the
current workflow state, which may already be several revisions ahead.
Swapping part and attempt under the same ID returns
`machine.ErrCommandConflict`. Missing authority returns
`machine.ErrUnresolved`.

For a [source checkpoint](checkpoint.md#confirm-a-source-command), use
`q.MachineRequest()` to obtain the same `Event` and `Input` that
`StageCommand` records. Pass the event's qualified string and those bytes
to `ConfirmCommand` with a fresh lookup of the committed record.

The input bytes start with `tuple/v1` and each declared field name in order,
each terminated by a NUL byte. The last component is the original tuple
label, for example `queueV1V2`, containing the kind and unsigned decimal
values in the same order. Keep the field order stable across upgrades.
Use this API when the typed tuple describes the complete command. If a
handler depends on additional request arguments, include those in the
schema or use the machine API with a complete application encoding.

## Check the example

Run `bash tests/typed-executor/verify.sh`. The Lean contract compares the
captured field names and values with the declared sources and checks that
later staging preserves previously queued occurrences. The [Go tests](../tests/typed-executor/upload_test.go)
exercise serialization, handler calls, retry keys and rejection of swapped
fields before provider invocation.

The `distinguishInputs` claim checks that two legal named inputs have the
same canonical bytes exactly when they match. The `reconcileTyped` claim
checks the captured plan for a fresh confirmed write, replay of a saved
receipt and rejection of a changed tuple. The [retry test](../tests/typed-executor/command_test.go)
races two requests after restoring a serialized store and checks that the
old plan still delivers the original arguments.
