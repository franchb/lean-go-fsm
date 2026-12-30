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
go run ./cmd > chart.json
./lean-go-fsm import-go chart.json -o model
./lean-go-fsm gen model/source/GoUpload.lean -o machine
for claim in chartSteps chartRuns guardedInternalMove guardedActivation0 guardedActivation1 bindGuardPayload selectGuardPayload; do
  grep -F "\"name\": \"GoUploadProofs.$claim\"" machine/proof-evidence.json
done
mkdir upload
go run ./cmd -named > upload/upload.go
go vet ./...
go test -race -count=1 ./...
