# Generation options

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
