#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$here/../.." && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp "$here"/{go.mod,go.sum,dynamic.go,link.go,link_test.go} "$work/"
cd "$work"
export PATH="$work:$PATH"
go generate ./...
go test -count=1 -v ./...

if lean-go-fsm import-stateless dynamic.go DynamicLink -o dynamic-model >dynamic.log 2>&1; then
  echo "import unexpectedly accepted PermitDynamic" >&2
  exit 1
fi
grep -E 'dynamic\.go:[0-9]+:[0-9]+: DynamicLink: unsupported configuration method PermitDynamic' dynamic.log
test ! -e dynamic-model
