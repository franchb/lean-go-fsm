# Preflight a workflow upgrade

Call `migration.Review(oldTable, newTable, renames, checkpoint, journal, before, after)` before deployment. The two exports use table/v1. Supply the same state rename pairs as `migration.New`. Each Go adapter restores a private checkpoint copy and returns a normalized View after restoration and at **each** journal cut. Include the complete data, identities, reply payloads, ordered intents, pending inputs and live and fired timer tokens. Use stable encodings and preserve deadline tie order.

* `Finite` compares startup and every old state/event cell, including disabled commands, silent handlers, targets and action order. Additions outside the old alphabet are outside this check.
* `History` compares just the supplied restore and journal. A changed field includes the first offending cut. A decode failure, missing adapter or incomplete trace produces `unsupported`. Only accept two matches. The caller must use read-only readers and ensure the views include all observable data.

The [separate Go project](../tests/consumer/compatibility_test.go) builds old and candidate reader binaries. Run `go -C tests/consumer test -run TestWorkflowCompatibility .`. The [Lean migration proof](../examples/order/proof/OrderCompatibility.lean) applies to Order's specific envelope transformation and operations for every finite suffix. It does not certify arbitrary adapter code or sampled histories.
