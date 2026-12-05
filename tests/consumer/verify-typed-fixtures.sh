#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$root"
go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm
"$work/lean-go-fsm" fixtures --typed examples/upload/source/Upload.lean > "$work/upload.json"
diff -u tests/consumer/uploadhandler/testdata/upload.json "$work/upload.json"

cd "$work"
cp -R "$root/examples/upload/"{source,proof,proof-contract.json} .
# Remove only the stale Ack. The remaining steps still replay and the class still exists.
sed -i 's/\.Ack 42 7, //' source/Upload/Fixtures.lean
if ./lean-go-fsm fixtures --typed source/Upload.lean > incomplete.json 2> rejection.log; then
  echo "exported a suite with no stale-acknowledgement witness" >&2
  exit 1
fi
grep -F 'missing reachable typed fixture witnesses: [Upload.Fixtures.Class.staleAck]' rejection.log
test ! -s incomplete.json

# With all witnesses present, a placeholder in the model's universal proof must still fail.
cp "$root/examples/upload/source/Upload/Fixtures.lean" source/Upload/Fixtures.lean
sed -i '/have ignored :/s/by cases s <;> rfl/by sorry/' source/Upload/Fixtures.lean
if ./lean-go-fsm fixtures --typed source/Upload.lean > unchecked.json 2> unchecked.log; then
  echo "exported a typed suite with an unfinished guard proof" >&2
  exit 1
fi
grep -F 'uses nonstandard axioms' unchecked.log | grep -F 'sorryAx'
test ! -s unchecked.json
