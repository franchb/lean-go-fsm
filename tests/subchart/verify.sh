#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$root" && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp "$here"/{go.mod,device_test.go} "$work/"
cp -R "$root/examples/subchart" "$work/model"
cd "$work"
./lean-go-fsm gen model/source/Device.lean -o machine
go test -count=1 -v ./...
