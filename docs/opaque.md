# Compare opaque IDs and versions

A scanner receives a reply for document `invoice` at version zero. The
document now refers to a replacement scan at version zero. To catch that
stale reply, compare the worker's instance ID with the durable instance ID
before comparing versions.

Use `fsmtest` to classify a reply against a reference read independently
from storage. Keep the concrete tokens for the handler. The test can
expect a small set of relations even when every run allocates fresh IDs.

```go
func classify(replyID, storedID *string, replyVersion, storedVersion *int) fsmtest.Relation {
    id := fsmtest.CompareID(replyID, storedID)
    if id != fsmtest.SameID {
        return id
    }
    return fsmtest.CompareVersion(replyVersion, storedVersion, cmp.Compare[int])
}
```

| Operands | Relation of the left operand to the right |
| --- | --- |
| Two IDs | `SameID` or `DifferentID` |
| Two versions | `Older`, `Equal` or `Newer` |
| Either or both missing | `LeftAbsent`, `RightAbsent` or `BothAbsent` |

Pass `nil` only when a field is missing. A pointer to zero or an empty
string represents a present value. Two missing IDs yield `BothAbsent`.
The version comparator runs only when both versions are present.

## When one example per relation is useful

- Use stable, immutable IDs with Go equality matching application identity.
  A reusable public name cannot identify an instance. If IDs are bytes,
  use an array or convert the bytes to a string before comparing them.
- Supply a stable total order within one version domain. Return a negative
  value for older, zero for equal and a positive value for newer. If versions
  reset on replacement, check identity first. For equality-only revision
  tokens, use [CheckRevisions](recovery.md#two-writers-with-the-same-revision).
- Group values together only when the decision depends on presence, identity
  and relative order. If it also depends on version gaps, counter overflow,
  special IDs or other stored references, test those distinctions separately.

The [SQLite consumer](../tests/consumer/opaque/scanner_test.go) advances the
version, reopens the database and submits the delayed reply. It then replaces
the instance under the same name and retries that reply. A missing version
must also leave the pending scan untouched. Finally, the replacement's valid
reply races the retired worker. Only the valid reply may set the verdict.
The test catches handlers that skip either comparison or turn absence into
zero.

These Go checks rely on the adapter preserving presence, reading the correct
row and supplying the order. They sample concrete executions. They add no
Lean claim about the adapter, persistence or untested values.

```sh
go test -race -count=1 ./fsmtest
go -C tests/consumer test -race -count=1 ./opaque
```
