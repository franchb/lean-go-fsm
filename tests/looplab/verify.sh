#!/usr/bin/env bash
# Build the importer, then use only its installed CLI from a separate Go module.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$here/../.." && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp "$here"/{go.mod,go.sum,door.go,door_test.go,hooks.go,hooks_test.go} "$work/"
cd "$work"
PATH="$work:$PATH" go generate ./...
go test -count=1 -v ./...

sed 's/emit("afterOpen")/panic("unexpected side effect")/' hooks.go > invalid.go
if "$work/lean-go-fsm" import-looplab invalid.go NewGate -o invalidmodel > failure.log 2>&1; then
  echo 'imported an unsupported callback' >&2
  exit 1
fi
grep -q 'notification callback' failure.log
test ! -e invalidmodel
