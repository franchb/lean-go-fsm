# Business outcomes in flat Go tables

A reservation handler can process a command, decline the reservation and
remember that decision. A disabled command leaves the state unchanged
and emits no actions. A transport error leaves the caller uncertain.
Test these three cases separately.

Add an outcome for each handled row in a [Go table](../tests/outcomes/table.go).

```go
Outcomes: []gotable.Outcome[string, string]{
    {Source: "new", Event: "reserveAvailable", Result: "Reserved"},
    {Source: "new", Event: "reserveUnavailable", Result: "SoldOut"},
    {Source: "declined", Event: "retry", Result: "SoldOut"},
},
```

Omit the field to keep the original behavior. With outcomes enabled, name
every handled reply, including silent loops. Use a label such as `NoReply`
when the handler intentionally returns no payload. Compilation rejects
missing, empty, duplicate and disabled entries. The native enum supports
255 distinct result labels and one disabled constructor.

Call `Decide(state, event)` on the compiled interpreter or in a generated
package with outcomes. It returns `Handled`, `Result`, `State` and ordered
`Actions`. A disabled event has an empty result. The interpreter also returns
an empty result on legacy tables. Existing `Step` calls remain valid.

The Lean contract checks the result against each declaration, the UTF-8
bytes used for extraction, and sequences of results. An upgrade may add
outcomes to a legacy table. Once declared, they must agree on all previous
pairs, including states that are now unreachable. The standalone consumer
compares Go decisions with the interpreter for every pair. Run it with
`bash tests/outcomes/verify.sh`.

## Test a handler's reply

Export a complete v4 suite from the outcome model.

```sh
lean-go-fsm fixtures --outcomes model/source/GoReservation.lean > outcomes.json
```

Use `fsmtest.ParseOutcomes` with the expected machine, initial state and
full event alphabet. Supply a fresh `fsmtest.OutcomeAdapter` per case to
`CheckOutcomes` or call `ReplayOutcomes` to return the first error. The
[standalone handler](../tests/outcomes/handler_test.go) demonstrates both.

`Send` returns the handled bit, the symbolic result (empty for a disabled
event) and a transport error. `Observe` reports the state and cumulative
ordered action log including startup. The runner checks every step including
setup. A lost reply is a transport error even when the store committed.
The v4 export includes startup actions and the number of tested commands.
Older fixture formats keep their existing behavior.

## Replay two consecutive commands

Use `fixtures --two-commands` with `fsmtest.Parse` and `fsmtest.Check`
for an existing v3 export. Use `fixtures --outcomes --two-commands`
with `ParseOutcomes` and `CheckOutcomes` for v4. Both runners check
the setup prefix, the first decision and intermediate observation, then
the second decision and final observation. `Replay` and `ReplayOutcomes`
return the first error. A fresh handler is required for each case.

The SDK requires exactly one pair for every reachable starting state and
ordered pair of events. Setup uses only handled commands. A disabled first
command leaves state and actions unchanged and the next command still runs.
A reservation refusal followed by retry returns `SoldOut` twice.

Check `spec.TestedCommands() == 2` to require pair coverage. When
`ConcurrentCommands()` is selected with a v3 suite, the SDK runs the
handled setup and races the final two commands from their common starting
state. The default sequential replay still observes both decisions in order.
When selecting handled or refused cases, a pair qualifies if either tested
command matches. The runner executes the entire pair once per selection.
