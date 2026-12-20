#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
cd "$root"
go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm
cp tests/snapshots/{go.mod,snapshot_test.go} "$work/"
cd "$work"
model="$root/examples/order/source/Order.lean"
./lean-go-fsm gen "$model" -o defaults
./lean-go-fsm gen --snapshot=none "$model" -o plain

# Omitting the codec changes only the public Go facade.
diff -ru --exclude=step.go defaults plain
if grep -Eq 'encoding/json|stateSnapshot|MarshalJSON|UnmarshalJSON' plain/step.go; then
  echo 'unexpected JSON snapshot code' >&2
  exit 1
fi
if ./lean-go-fsm gen --snapshot=unknown "$model" -o bad; then
  echo 'unknown snapshot mode accepted' >&2
  exit 1
fi
test ! -e bad
go test -count=1 ./...
