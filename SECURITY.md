# Security policy

## Reporting a vulnerability

Report vulnerabilities privately through GitHub's
[private vulnerability reporting](https://github.com/franchb/lean-go-fsm/security/advisories/new)
for this repository. Do not open a public issue or pull request with an
unfixed bypass. If you cannot use GitHub, write to hello@franchb.com.

Include the lean-go-fsm tag or commit, the Lean and Go versions, and a minimal
model or Go program that reproduces the problem.

## What counts as a vulnerability

- `lean-go-fsm gen` publishes a package, validation report or proof evidence
  although a check it runs failed, or publishes files that differ from the
  checked ones.
- A generated `Step` (or `StepInput`, `StepEffects`, `Enabled`, ...) returns a
  state or action list that differs from the Lean model for an input a Go
  caller can build without `unsafe` or reflection.
- `fixtures`, `diff`, `diff --check-snapshots` or the migration and replay
  helpers report agreement where the models or snapshots disagree.
- The runner, `sqliteoutbox` or `durable` packages lose, duplicate beyond
  their documented at-least-once delivery, or reorder effects.

Proof checking itself is done by
[lean-go](https://github.com/franchb/lean-go); report a bypass of
`lean-go check-proofs` there (see its
[SECURITY.md](https://github.com/franchb/lean-go/blob/main/SECURITY.md)).
Limits that [THREAT_MODEL.md](THREAT_MODEL.md) already states are not
vulnerabilities by themselves.

## Supported versions

This project is in alpha. Fixes go into the next prerelease only; earlier tags
are not patched.
