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

go run ./cmd | ./lean-go-fsm import-go - -o model
./lean-go-fsm gen model/source/GoSession.lean -o machine
for claim in validChart callSteps callRuns splitCallPlans childFirst dispatchCall stageOnCommit; do
  grep -F "\"name\": \"GoSessionProofs.$claim\"" machine/proof-evidence.json
done
go vet ./...
go test -race -count=1 ./...

# Hiding all composition claims must not silently select flat dispatch.
jq '.claims |= map(select(.theorem | test("[.](validChart|callSteps|callRuns|splitCallPlans|childFirst|dispatchCall)$") | not))' \
  model/proof-contract.json > stripped.json
cp stripped.json model/proof-contract.json
if ./lean-go-fsm gen model/source/GoSession.lean -o stripped > stripped.log 2>&1; then
  echo "generated a flat executor without composition claims" >&2
  exit 1
fi
test ! -e stripped
grep -F 'executor contract and source disagree on subchart composition' stripped.log
