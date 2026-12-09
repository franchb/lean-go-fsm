# Agent guide

Instructions for coding agents working in this repository. Read
[CONTRIBUTING.md](CONTRIBUTING.md) first; this file summarizes it and adds the
working rules.

## Tools

Go 1.27.4 and Lean/Lake 4.36.0. The extractor is the lean-go version pinned in
`go.mod`.

## Checks before a pull request

```sh
lake build
gofmt -l .            # must print nothing
go vet ./...
go test -count=1 ./...
```

Then run the CI steps in `.github/workflows/ci.yml` that cover the change and
list in the pull request which ran and which did not. Lean builds are memory
heavy; run one at a time.

## Generated files

Generated packages, IR, validation reports, proof evidence, fixtures, oracle
tables and graphs are tracked. Never edit them by hand; regenerate with
`go run ./cmd/lean-go-fsm gen <source> -o <dir>` and the other commands in the
CI workflow.

## Git and pull requests

- Work on a feature branch; never push to `main` and never force-push a shared
  branch.
- Conventional commit titles (`feat(statechart): ...`, `fix: ...`,
  `docs: ...`). Pull requests are squash-merged.
- Do not weaken, skip or delete checks or tests to make CI pass.

## Claims

Documentation must match the code. Say "proved" only for what a kernel-checked
theorem in a proof contract states, and "tested" for Go behavior; see
[THREAT_MODEL.md](THREAT_MODEL.md). For writing contracts, see lean-go's
[spec-authoring skill](https://github.com/franchb/lean-go/blob/main/skills/spec-authoring/SKILL.md).
