# Threat model

This file is an index of what lean-go-fsm checks, tests and trusts. The
details are in the README section
[What is and is not guaranteed](README.md#what-is-and-is-not-guaranteed) and
in lean-go's
[THREAT_MODEL.md](https://github.com/franchb/lean-go/blob/main/THREAT_MODEL.md).
If they disagree with this file, they and the code are authoritative.

## How a machine reaches Go

`lean-go-fsm gen` (see [Generate and verify](README.md#generate-and-verify))
runs the pinned lean-go extractor (the version in [go.mod](go.mod)) with
native output and required translation validation, then runs
`lean-go check-proofs --require-validation ... --revalidate`. It publishes the
package, `machine.ir.json`, `machine.validation.json` and `proof-evidence.json`
together only after every check succeeds.

## Checked by the Lean kernel

- The source `step` semantics and the properties named in each proof contract
  (safety, precedence, traces, flattening of statecharts, and so on).
- Translation validation of the extracted IR, with lean-go's meaning:
  returning executions agree with the source, and return witnesses are
  checked on sampled inputs. Termination is not proved.
- Lean-side checks of exported conformance fixtures (replay and coverage), as
  described in [Test a Go handler against the model](README.md#test-a-go-handler-against-the-model).

## Tested, not proved

- The Go emitter, the generated `Step` facade and the Go compiler. CI compares
  every flat order, connection and rollout state/event pair with independently
  evaluated Lean results, runs the hierarchical Lean oracle for upload, and
  fuzzes Go event sequences ([CI workflow](.github/workflows/ci.yml)).
- The hand-written Go code: the `runner`, `migration`, `replay`,
  `effectpayload`, `sqliteoutbox`, `sqlitedeadline` and `deferqueue` packages, the Go adapters
  in `deadline` and `childwork` around their generated machines, and the
  durable examples. They have Go tests, not Lean proofs.

## Trusted

- Everything lean-go trusts: the Lean kernel and toolchain, the IR semantics
  and JSON bridge, the IR-to-Go printer and runtime, the Go compiler (see
  lean-go's threat model).
- The Lean DSL and model sources under `Lean/` and in each example, which are
  elaborated with macros enabled.
- Human review of each proof contract's expected statements.

## Outside the proofs

From the README: the application owns event serialization, database
atomicity, timer delivery and external side effects. Lean proves the modeled
decisions and action order, not their delivery.

## Not defended against

- Hostile Lean code during generation. As in lean-go, the proof build is not
  sandboxed and runs with your permissions; build untrusted models in a
  disposable container or virtual machine.
- Wrong specifications: the kernel checks that a theorem proves the expected
  statement, not that the statement matches your requirement.

## Reporting

See [SECURITY.md](SECURITY.md).
