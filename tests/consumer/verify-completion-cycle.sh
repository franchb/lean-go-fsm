#!/usr/bin/env bash
# The checkout's Approved -> ReadyToCharge rule is unconditional. Add the reverse edge.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
(cd "$root" && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cd "$work"
cp -R "$root/examples/checkout/"{source,proof,proof-contract.json} .
sed -i '/| .Approved, .always =>/a\    | .ReadyToCharge, .always => some (.external (.direct .Approved) [])' source/CheckoutChart.lean
if ./lean-go-fsm gen source/Checkout.lean -o machine > rejection.log 2>&1; then
  echo "accepted an unconditional transition cycle" >&2
  exit 1
fi
if ! grep -Fq 'Leaf.ReadyToCharge' rejection.log || ! grep -Fq 'rank' rejection.log; then
  cat rejection.log >&2
  exit 1
fi
test ! -e machine
echo "Lean rejected the automatic cycle before generation."
