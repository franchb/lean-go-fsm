# Replay a TLC trace against a Go handler

The [reservation consumer](../tests/consumer/tlc/reservation_test.go) uses a
JSON counterexample from TLC, the TLA+ model checker. The model declines a
reservation, restores inventory and retries the same request. A handler
that keeps the original receipt but returns a fresh decision fails at
`step 3 (Retry, state 3 -> 4) at Reservation:18:14`. Only two commands
reach the handler.

```go
rules := map[string]tlc.Rule[request, observation]{
    "Reserve": {Map: reserve},
    "Restock": {Ignore: true},
    "Retry":   {Map: reserve},
}
err := tlc.Replay(trace, rules, h.send)
```

Import `github.com/franchb/lean-go-fsm/fsmtest/tlc`. Supply a fresh handler
in the expected initial state. Each action name needs an exact match.

- A mapping reads a `tlc.Step` and returns the Go input, expected observation
  and an error. Decode `Before`, `After` and any parameter bindings in
  `Context` as JSON. Reject missing required values. The example reads the
  request ID from `Context`, inventory availability from `Before`, and
  receipt ID and expected reply from `After`.
- Ignore an action only when it needs no Go call. Here `Restock` changes the
  inventory reading supplied on the next call. An ignore rule skips every
  occurrence with that name.
- Keep mappings independent of the handler. The runner maps the whole path
  before dispatch. It rejects empty paths, unmapped actions, conflicting
  rules and traces that ignore every step.
- Return the actual observation from the handler and use an error for a
  failed call. Replay stops at the first error or difference. Comparison
  uses `reflect.DeepEqual`, including slice order and nil versus empty
  slices. Diagnostics preserve TLC state numbers and the action's source
  location when supplied.

Use TLC's `-dumpTrace json` format with numbered state records and action
triples in path order. The runner checks that each edge agrees with both
numbered states. It visits a closing edge back to an earlier state or to
itself once. An unnamed action requires an explicit rule for the name TLC
emits. The consumer is responsible for the initial conditions, mapping
and observations. This Go test covers only that projection of the given
trace. It establishes neither refinement nor a liveness property and adds
no Lean proof claims.

## Run the example

The checked-in [trace](../tests/consumer/tlc/testdata/reservation.json)
runs with Go alone.

```sh
go test -race -count=1 ./fsmtest/tlc
go -C tests/consumer test -race -count=1 ./tlc
```

To regenerate the trace from [Reservation.tla](../tests/consumer/tlc/testdata/Reservation.tla),
use Java and the [TLC build pinned in CI](https://raw.githubusercontent.com/tlaplus/vscode-tlaplus/96ad1f0b73619c56909928f4e1c2d7437060b8b3/tools/tla2tools.jar).
The TLA+ extension repository retains this JAR at a fixed commit. The
upstream v1.8.0 download changes as new builds are published.
The script uses `-invlevel 4` to deliberately trigger a counterexample at
the fourth state. It requires TLC's invariant violation exit code (12).
Pass a destination path as the first argument to write a separate file.

```sh
export TLA2TOOLS_JAR="$(mktemp)"
curl --fail --location --retry 5 https://raw.githubusercontent.com/tlaplus/vscode-tlaplus/96ad1f0b73619c56909928f4e1c2d7437060b8b3/tools/tla2tools.jar -o "$TLA2TOOLS_JAR"
echo "c953c663948041f6b198935952233aacc09bef81784c929acb26eae07bedc72c  $TLA2TOOLS_JAR" | sha256sum --check && bash tests/consumer/tlc/generate.sh
git diff --exit-code -- tests/consumer/tlc/testdata/reservation.json
```
