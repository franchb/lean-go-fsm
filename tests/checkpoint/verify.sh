#!/usr/bin/env bash
# Run after lake build. The reader uses these two roots directly, with no FSM facade.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
go tool lean-go generate --strict-go --mode native --validate require \
  --source-dir checkpoint/source --module SourceCheckpoint \
  --root SourceCheckpoint.scan --root SourceCheckpoint.choose \
  --out "$work/native" --ir-output "$work/checkpoint.ir.json"
diff -ru checkpoint/internal/native "$work/native"
diff -u checkpoint/checkpoint.ir.json "$work/checkpoint.ir.json"
diff -u checkpoint/checkpoint.validation.json "$work/checkpoint.validation.json"
go tool lean-go check-proofs --contract checkpoint/proof-contract.json \
  --manifest "$work/native/manifest.json" \
  --require-validation "$work/checkpoint.validation.json" --revalidate \
  --evidence checkpoint/proof-evidence.json

lake env lean --run tests/checkpoint/Oracle.lean > "$work/observations"
CHECKPOINT_ORACLE="$work/observations" go test -race -count=1 -tags checkpointoracle ./checkpoint
go -C tests/consumer test -race -count=1 ./checkpoint
