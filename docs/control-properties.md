# Control properties in Go tables

Once cancellation begins, no event may return the service to the active
state. Once it finishes, a duplicate acknowledgement may succeed, but
the service must refuse a new cancellation. Declare these rules alongside
the table's action rules.

```go
Properties: []gotable.Property{
    gotable.ClosedSet(Cancelling, Cancelled),
    gotable.Absorbing(Cancelled),
    gotable.Refused(Cancelled, Cancel),
},
```

| Starting state | Input | Result | Rule checked |
| --- | --- | --- | --- |
| Cancelling | Acknowledge | Enter Cancelled | The transition stays in the closed set. |
| Cancelled | Inspect | Stay in Cancelled and emit Audit | The absorbing state allows actions. |
| Cancelled | Acknowledge | Handle silently and stay in Cancelled | Duplicate acknowledgements are allowed. |
| Cancelled | Cancel | Handle silently and stay in Cancelled | The event must be disabled, so this violates refusal. |
| Cancelling | Inspect | Return to Active silently | The transition violates closure. |
| Cancelled | Retry | Return to Cancelling | The transition violates absorption even though it stays in the set. |

`ClosedSet` requires one or more distinct declared states. `Absorbing`
expresses the same rule for one state. Both apply to every event at each
reachable member.

`Refused` requires `enabled = false` for the named event whenever its
source state is reached. A handled business refusal still has
`enabled = true` and would fail this check. Put all three rules outside
`PerCycle` because they apply for the entire lifetime of the machine.

`Table.Coverage` lists each unreachable member in `Vacuous` with its
property index. A reachable source covers a refusal rule even when no
state handles the event. `StrictCoverage` still requires every declared state,
event and action to have a witness. An upgrade inherits the properties
and checks them against the expanded event alphabet.

## Check the evidence

The [standalone consumer](../tests/gotable/cancellation.go) adds an
inspection command to an existing model. Run `bash tests/gotable/verify.sh`
from the repository root to generate the upgraded machine, check the proof
contract and exercise its Go implementation.

Each generated safety claim covers every finite stream of events from
startup in the Lean model. On a violation, `Table.Check` returns a
`*gotable.Violation` wrapped with the property index. The
`counterexample` command creates a separate diagnostic project. Running
`gen` on that project checks that the trace violates the rule and that no
shorter event sequence violates it. The consumer tests check a silent
departure from the closed set and a handled cancellation after completion.

The Go tests check generated dispatch and replay against observations.
The Lean claims cover the model. An application must supply accurate
observations and test its own persistence and delivery behavior.
