# Contributing

Useful contributions include models the DSL or extractor rejects or
mistranslates, focused tests, and changes to the Lean library, the generator
or the Go helpers that come with evidence.

## Tools

- Go 1.27.4.
- Lean and Lake 4.36.0, as named in [`lean-toolchain`](lean-toolchain).
- Graphviz `dot` for the graph check (`go test -tags graphcheck ./tests/graphs`).
- A C compiler with CGO enabled for the SQLite examples and outbox.

The extractor is the lean-go release pinned in [go.mod](go.mod); you do not
need a lean-go checkout.

## Before sending a change

From the repository root:

```sh
lake build
go vet ./...
go test -count=1 ./...
```

The Lean tests, conformance fixtures, upgrade consumers, graph check, oracle
comparisons and fuzzing run in the
[CI workflow](.github/workflows/ci.yml); it lists the exact commands, for
example `lake env lean tests/DSL.lean` and `bash tests/upgrade/verify.sh`. Run
the ones that cover your change and report in the pull request which checks
you ran and which you could not.

## Regenerate tracked artifacts

Generated Go packages, IR, validation reports, proof evidence, fixtures,
oracle tables and graphs are tracked. Never edit them by hand. Regenerate a
machine with the CLI from the same checkout, for example:

```sh
go run ./cmd/lean-go-fsm gen examples/order/source/Order.lean -o examples/order/machine
```

Running `gen` at an existing output verifies byte equality; generate into a
fresh directory to inspect a changed machine before replacing it. CI
regenerates every example and compares the fixtures, oracle rows and graphs,
so the full list of commands is in the workflow.

## Proof contracts

Each model pairs every theorem with a separately declared expected
proposition in its `proof-contract.json`; see
[Generate and verify](README.md#generate-and-verify). Review the requirement,
the proof, the generated package and the evidence together. The rules for
contracts are lean-go's
[proof contracts](https://github.com/franchb/lean-go/blob/main/docs/proof-contracts.md).

## Releases

Releases are alpha prerelease tags `v0.1.0-alpha.N`; see
[CHANGELOG.md](CHANGELOG.md).

Contributions are licensed under the project's
[Apache License 2.0](LICENSE).
