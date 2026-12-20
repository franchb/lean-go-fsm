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
for claim in safe0 safe1 safe2 preserves migrateMemory; do
  grep -F "GoCancellationProofs.$claim" cancellation/proof-evidence.json
done
for table in old new unsafe; do
  go run ./cmd/export "$table" > "$table.json"
done
if lean-go-fsm upgrade-go old.json unsafe.json -o invalid-update > invalid-effective.json 2> incompatible.log; then
  echo "accepted an unsafe added command"
  exit 1
fi
grep -F "decline" incompatible.log
test ! -e invalid-update
test ! -s invalid-effective.json
lean-go-fsm upgrade-go old.json new.json -o upgrade > effective.json
grep -F 'GoCheckoutProofs.preserves' revised/proof-evidence.json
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

# Check each failing model separately, including minimality over refused inputs.
check_cancellation_violation() {
  local model=$1 kind=$2 events=$3
  go run ./cmd/export "$model" > "$model.json"
  if lean-go-fsm import-go "$model.json" -o "unsafe-$model"; then
    echo "accepted a $kind violation" >&2
    exit 1
  fi
  test ! -e "unsafe-$model"
  lean-go-fsm counterexample "$model.json" -o "$model-diagnostic" > "$model-witness.json"
  jq -e --arg kind "$kind" --argjson events "$events" \
    '.property.kind == $kind and [.trace[].event] == $events' "$model-witness.json"
  lean-go-fsm gen "$model-diagnostic/source/GoCancellation.lean" -o "$model-package"
  grep -F 'GoCancellationProofs.violation' "$model-package/proof-evidence.json"
  grep -F 'GoCancellationProofs.minimal' "$model-package/proof-evidence.json"
}
check_cancellation_violation escape closed-set '["cancel", "inspect"]'
check_cancellation_violation silent-cancel refused '["cancel", "ack", "cancel"]'
