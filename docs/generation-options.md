# Generation options

## Check the toolchain offline

Run `lean-go-fsm preflight` before generation to compare the required
and detected versions of Go, Lean, Lake and lean-go. The command checks all
four tools and exits with a nonzero status if any check fails. A failed
check includes a suggested fix.

The command runs the local Go toolchain in a temporary copy of the module
files embedded in the CLI. It ignores the caller's Go workspace, disables
module and toolchain downloads and uses the same pinned extractor as
`gen`. It can populate the normal Go build cache. For elan proxies it uses
`elan run` with the pinned release and requires a local installation.

For this release, put Go 1.27.4 and Lean 4.36.0 with its bundled Lake on
`PATH`. The extractor checks the Lean release commit, and Go 1.27.5 fails
the strict version check even if the application's tests pass.

On a new machine, prepare the module cache while connected. In a matching
source checkout, run `go mod download github.com/franchb/lean-go`. With a
standalone CLI, use the version printed in the preflight diagnostic. For
example, run `go mod download github.com/franchb/lean-go@v0.1.0-alpha.20`.
Then run `lean-go-fsm preflight` again.

## Store state identifiers in the application

By default, generated `State` values have JSON methods that encode a schema
version, machine name and state constructor. If the application already owns
its storage format, omit these methods when generating the package.

```sh
lean-go-fsm gen --snapshot=none examples/order/source/Order.lean -o plain
```

Use a fresh output directory when changing modes. The generator checks an
existing directory for exact equality and leaves it unchanged on a mismatch.
Both modes use the same Lean model, extraction, validation and proof checks.
The [standalone consumer](../tests/snapshots/verify.sh) compares the order
machine's initial state, node membership, enabled events, next states and
ordered actions in both modes.

With `--snapshot=none`, map public states to your own stored identifiers and
reject unknown identifiers on restore. Calling `json.Marshal` directly on a
state can silently return `{}`. Use the default mode with the `workflow`
generator, which requires the generated JSON methods to persist and restore
state.
