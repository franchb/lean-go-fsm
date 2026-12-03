#!/usr/bin/env bash
# Build a candidate model and restore real state snapshots from the alpha.6 module.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$here/../.." && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cd "$work"
go mod init example.org/upload-upgrade
mod=github.com/franchb/lean-go-fsm
go get "$mod/examples/upload@v0.1.0-alpha.6"
old=$(go list -m -f '{{.Dir}}' "$mod")/examples/upload
./lean-go-fsm export "$old/source/Upload.lean" > old.json

mkdir candidate
cp -R "$old/source" "$old/proof" "$old/proof-contract.json" candidate/
chmod -R u+w candidate
(cd candidate && git apply "$here/testdata/candidate.patch")
./lean-go-fsm export candidate/source/Upload.lean > new.json
./lean-go-fsm gen candidate/source/Upload.lean -o revised/machine
# Use the same Go session adapter with the new generated package.
sed "s|$mod/examples/upload/machine|example.org/upload-upgrade/revised/machine|" "$old/upload.go" > revised/upload.go

status=0
./lean-go-fsm diff --check-snapshots old.json new.json > report.txt || status=$?
if [[ $status != 3 ]]; then
  cat report.txt >&2
  echo "expected snapshot migration exit 3, got $status" >&2
  exit 1
fi
cp "$here/testdata/upgrade_test.go" .
go test -v -count=1 .
