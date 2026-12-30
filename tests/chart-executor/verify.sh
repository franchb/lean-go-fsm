#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$root" && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp -R "$here"/{go.mod,go.sum,*.go,cmd} "$work/"
cd "$work"
go mod edit -replace "github.com/franchb/lean-go-fsm=$root"

go run ./cmd | ./lean-go-fsm import-go - -o model
./lean-go-fsm gen model/source/GoTransfer.lean -o machine
for claim in chartStart chartSteps chartRuns splitLifecycle openChart dispatchStartup preserveLifecycle openOnce orderedStartup discardRolledBack; do
  grep -F "\"name\": \"GoTransferProofs.$claim\"" machine/proof-evidence.json
done
./lean-go-fsm fixtures --lifecycle model/source/GoTransfer.lean > lifecycle.json
./lean-go-fsm fixtures --lifecycle --two-commands model/source/GoTransfer.lean > lifecycle-pairs.json
go vet ./...
go test -race -count=1 ./...

# Even removing all three startup roots and their lifecycle claims leaves a
# chart. Keep its structural proofs and require the original startup contract.
jq '.roots |= map(select(test("[.](openResult|transactionalStartup|externalStartup)$") | not)) |
    .claims |= map(select(.theorem | test("[.](splitLifecycle|openChart|dispatchStartup|preserveLifecycle|openOnce|orderedStartup)$") | not))' \
    model/proof-contract.json > stripped.json
cp stripped.json model/proof-contract.json
if ./lean-go-fsm gen model/source/GoTransfer.lean -o stripped > stripped.log 2>&1; then
  echo "generated a flat executor from a chart with no startup roots" >&2
  exit 1
fi
test ! -e stripped
grep -F 'executor requires the openResult root' stripped.log

# A contract that hides every chart claim is indistinguishable from a flat
# contract by JSON alone. The staged Lean module still declares startup.
jq '.claims |= map(select(.theorem | test("[.](validChart|chartStart|chartSteps|chartRuns)$") | not))' \
  stripped.json > model/proof-contract.json
if ./lean-go-fsm gen --snapshot=none model/source/GoTransfer.lean -o hidden > hidden.log 2>&1; then
  echo "generated a flat executor after removing all chart metadata" >&2
  exit 1
fi
test ! -e hidden
grep -F 'flat executor conflicts with chart startup declaration GoTransfer.openResult' hidden.log
