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
