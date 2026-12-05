#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
(cd "$root" && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cd "$work"
cp -R "$root/examples/checkout/"{source,proof,proof-contract.json} .
reject() {
  if ./lean-go-fsm gen source/Checkout.lean -o machine > rejection.log 2>&1; then
    echo "accepted $1" >&2
    exit 1
  fi
  if ! grep -Fq "$2" rejection.log || ! grep -Fq "$3" rejection.log; then
    cat rejection.log >&2
    exit 1
  fi
  test ! -e machine
  echo "Lean rejected $1 before generation."
}

chart=source/CheckoutChart.lean
# Add the reverse of the unconditional Approved -> ReadyToCharge transition.
sed -i '/| .Approved, .always =>/a\    | .ReadyToCharge, .always => some (.external (.direct .Approved) [])' "$chart"
reject "the automatic cycle" "Leaf.ReadyToCharge" "rank"

# Restore the valid chart, then let C append itself on every delivery.
sed 's/\[.emit .AuditC\]/[.emit .AuditC, .raise .C]/' "$root/examples/checkout/$chart" > "$chart"
reject "the self-raising event cycle" "Audit.C" "cost"
