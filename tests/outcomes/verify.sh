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
go run ./cmd
lean-go-fsm gen --snapshot=none model/source/GoReservation.lean -o plain
diff -ru --exclude=step.go --exclude=executor.go machine plain
# The executor imports its own package's internal implementation.
diff -u <(sed 's|example.org/reservation/machine/internal/native|example.org/reservation/plain/internal/native|' machine/executor.go) plain/executor.go
lean-go-fsm fixtures --outcomes model/source/GoReservation.lean > outcomes.json
lean-go-fsm fixtures --outcomes --two-commands model/source/GoReservation.lean > pairs.json
grep -F 'GoReservationProofs.outcomeStreams' machine/proof-evidence.json
grep -F 'GoReservationProofs.oldOutcomes' machine/proof-evidence.json
grep -F 'GoReservationProofs.checkOutcomeExecutions' machine/proof-evidence.json
grep -F 'GoReservationProofs.coverOutcomeExecutions' machine/proof-evidence.json
go vet ./...
go test -race -count=1 ./...
