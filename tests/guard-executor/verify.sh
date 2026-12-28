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
go mod edit -replace "github.com/franchb/lean-go-fsm=$root" -replace "example.org/policy=$root/tests/rules"
go run ./cmd | ./lean-go-fsm import-go - -o model
./lean-go-fsm gen model/source/GoUpload.lean -o machine
for claim in explainGuards chartSteps chartRuns splitLifecycle openChart dispatchStartup dispatchInOrder discardRolledBack; do
  grep -F "\"name\": \"GoUploadProofs.$claim\"" machine/proof-evidence.json
done
mkdir trace
go run ./cmd -trace > trace/trace.go
go vet ./...
go test -race -count=1 ./...
