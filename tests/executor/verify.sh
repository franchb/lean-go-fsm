#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$root" && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp -R "$here"/{go.mod,go.sum,*.go,cmd,testdata} "$work/"
cd "$work"
go mod edit -replace "github.com/franchb/lean-go-fsm=$root"
export PATH="$work:$PATH"

go run ./cmd > declaration.json
lean-go-fsm import-go declaration.json -o model
source_file=source/GoCancellation.lean
lean-go-fsm gen --snapshot=none "model/$source_file" -o machine
for claim in bindHandlers splitPlans releaseOnCommit dispatchInOrder discardRolledBack \
  stageOnCommit acknowledgeHead preservePending \
  matchReceipt reconcileCommand retainDecision \
  replayCommits commitBoundary strictRedelivery strictFreshReplay retainPending preserveOperations \
  journal_in_order journal_isolation \
  replayPages; do
  grep -F "\"name\": \"GoCancellationProofs.$claim\"" machine/proof-evidence.json
done
lean-go-fsm fixtures --complete "model/$source_file" > singles.json
lean-go-fsm fixtures --two-commands "model/$source_file" > pairs.json
lean-go-fsm import-go testdata/silent.json -o empty
lean-go-fsm gen empty/source/GoSilent.lean -o silent
go run ./cmd upgrade | lean-go-fsm upgrade-go declaration.json - -o v2 > effective.json
lean-go-fsm gen --snapshot=none "v2/$source_file" -o upgraded
go vet ./...
go test -race -count=1 ./...

# Change only the candidate source in a disposable project. The contract and
# reference Step stay fixed. A tool failure elsewhere must not pass the test.
reject_mutation() {
  local name=$1 edit=$2 diagnostic=$3
  cp -R model "$name"
  sed "$edit" "model/$source_file" > "$name/$source_file"
  if lean-go-fsm gen "$name/$source_file" -o "bad-$name" > "$name.log" 2>&1; then
    echo "accepted $name" >&2
    exit 1
  fi
  test ! -e "bad-$name"
  grep -F 'error: GoCancellationProofs.lean:' "$name.log"
  grep -F "$diagnostic" "$name.log"
}
reject_mutation reordered \
  's/(\.cons \.SuspendAccess (\.cons \.RemoveShares /(.cons .RemoveShares (.cons .SuspendAccess /' \
  'tx ++ post = (stepResult State.Active Event.Cancel)'
reject_mutation early-delivery \
  's/if confirmed then pending else .nil/if confirmed then pending else pending/' \
  'releaseActions false work'
