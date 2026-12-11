#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$root" && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp "$here"/{go.mod,transfer_test.go} "$work"
cp -R "$root/examples/historyentry" "$work/model"
cd "$work"
chart=model/source/TransferChart.lean
sed 's/some ⟨.Inspect, by decide⟩/some ⟨.Paused, by decide⟩/' "$root/examples/historyentry/source/TransferChart.lean" > "$chart"
if ./lean-go-fsm gen model/source/Transfer.lean -o machine > invalid.log 2>&1; then
  echo 'accepted a history fallback outside its owner' >&2
  exit 1
fi
if ! grep -F -A2 'Tactic `decide` proved that the proposition' invalid.log |
     grep -F -A1 'Node.Transfer ∈ path Leaf.Paused' | grep -Fxq 'is false'; then
  cat invalid.log >&2
  exit 1
fi
test ! -e machine
cp "$root/examples/historyentry/source/TransferChart.lean" "$chart"
./lean-go-fsm gen model/source/Transfer.lean -o machine
go test -count=1 -v ./...
