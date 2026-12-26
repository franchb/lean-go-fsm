#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$here/../.." && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp "$here"/{go.mod,go.sum,signatures.go,signatures_test.go,heartbeat.go,heartbeat_test.go,lifecycle.go,lifecycle_test.go,pulse.go,pulse_test.go} "$work/"
cd "$work"
export PATH="$work:$PATH"
go generate ./...
go test -race -count=1 -v ./...
sed 's/emit("openSocket")/emit(variable)/' lifecycle.go > computed.go
if lean-go-fsm import-stateless computed.go Session -o rejected 2>rejected.log; then
  echo "accepted a computed notification"
  exit 1
fi
grep 'expected a literal UTF-8 string label' rejected.log
test ! -e rejected
