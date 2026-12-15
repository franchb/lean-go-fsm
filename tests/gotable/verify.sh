#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$root" && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp -R "$here"/{go.mod,*.go,cmd} "$work/"
cd "$work"
go mod edit -replace "github.com/franchb/lean-go-fsm=$root"
export PATH="$work:$PATH"
go generate .
go vet ./...
go test -race -count=1 -v ./...
# A diagnostic proof is deliberately separate from normal generation.
if lean-go-fsm import-go "$here/invalid.json" -o unsafe 2>failure.log; then
  echo "accepted early dispatch"
  exit 1
fi
test ! -e unsafe
grep -F 'dispatch' failure.log
lean-go-fsm counterexample "$here/invalid.json" -o diagnostic > witness.json
grep -F '"event":"ship"' witness.json
lean-go-fsm gen diagnostic/source/GoEarlyDispatch.lean -o diagnostic-package
grep -F 'GoEarlyDispatchProofs.minimal' diagnostic-package/proof-evidence.json
