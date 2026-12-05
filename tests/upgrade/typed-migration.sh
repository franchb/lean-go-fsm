#!/usr/bin/env bash
# Prove compatibility against the published upload model and restore its Go snapshot.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
mod=github.com/franchb/lean-go-fsm
baseline=v0.1.0-alpha.22
(cd "$root" && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cd "$work"
go mod init example.org/upload-migration
go get "$mod@$baseline"
old=$(go list -m -f '{{.Dir}}' "$mod")/examples/upload
cp "$here/testdata/write_waiting_test.go" .
go test -v -count=1 write_waiting_test.go

go mod edit -replace "$mod=$root"
cp "$here/testdata/read_waiting_test.go" .
go test -v -count=1 read_waiting_test.go

# Check that the reference in the normal upload contract is exactly the released
# model with a namespace change, including its independent control chart.
example="$root/examples/upload"
for module in Upload UploadChart; do
  sed 's/Upload/LegacyUpload/g' "$old/source/$module.lean" | cmp - "$example/proof/Legacy$module.lean"
done
jq -e 'any(.claims[]; .name == "UploadMigrationProofs.future_behavior")' "$example/machine/proof-evidence.json"

mkdir model
cp -R "$example/source" "$example/proof" "$example/proof-contract.json" model/
./lean-go-fsm export "$old/source/Upload.lean" > old.json
./lean-go-fsm graph old.json | cmp - "$old/model.dot"
./lean-go-fsm export model/source/Upload.lean > new.json
cmp old.json new.json
(cd model && git apply "$here/testdata/effect-argument.patch")
./lean-go-fsm export model/source/Upload.lean > changed.json
cmp new.json changed.json
if ./lean-go-fsm gen model/source/Upload.lean -o changed/machine > rejection.log 2>&1; then
  echo "accepted a changed timer argument" >&2
  exit 1
fi
if ! grep -q 'UploadMigrationProofs.lean' rejection.log || ! grep -q 'case ArmTimer' rejection.log; then
  cat rejection.log >&2
  exit 1
fi
test ! -e changed/machine
echo "Lean rejected the changed ArmTimer argument with identical finite tables."
