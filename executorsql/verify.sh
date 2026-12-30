#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
go tool lean-go generate --strict-go --mode native --validate require \
  --source-dir executorsql/source --module ExecutorDelivery \
  --root ExecutorDelivery.available --root ExecutorDelivery.current --root ExecutorDelivery.permitted \
  --out "$work/native" --ir-output "$work/delivery.ir.json"
diff -ru executorsql/internal/native "$work/native"
diff -u executorsql/delivery.ir.json "$work/delivery.ir.json"
diff -u executorsql/delivery.validation.json "$work/delivery.validation.json"
go tool lean-go check-proofs --contract executorsql/proof-contract.json \
  --manifest "$work/native/manifest.json" \
  --require-validation "$work/delivery.validation.json" --revalidate \
  --evidence executorsql/proof-evidence.json
go test -race -count=1 ./executorsql
