#!/usr/bin/env bash
# Build the importer, then use only its installed CLI from a separate Go module.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$here/../.." && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp "$here"/{go.mod,go.sum,door.go,door_test.go} "$work/"
cd "$work"
PATH="$work:$PATH" go generate ./...
go test -count=1 -v ./...
