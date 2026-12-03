#!/usr/bin/env bash
# Save control snapshots with alpha.6 and restore them with two revised models.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
root=$(cd "$here/../.." && pwd)
(cd "$root" && go build -buildvcs=false -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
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

conn=$(dirname "$old")/connection
./lean-go-fsm export "$conn/source/Connection.lean" > connection-old.json
mkdir connection
cp -R "$conn/source" "$conn/proof" "$conn/proof-contract.json" connection/
chmod -R u+w connection
sed -i 's/Connecting/Dialing/g' connection/source/Connection.lean connection/proof/ConnectionProofs.lean
./lean-go-fsm export connection/source/Connection.lean > connection-new.json
./lean-go-fsm gen connection/source/Connection.lean -o revised/connection
cp "$here/testdata/"*-renames.json .
./lean-go-fsm diff --check-snapshots --renames connection-renames.json connection-old.json connection-new.json > connection-report.txt
./lean-go-fsm diff --check-snapshots --renames upload-renames.json old.json new.json > upload-report.txt

# The first process wrote snapshots with the tagged packages. The second
# imports the candidate migration helper and both revised generated packages.
cp go.mod current.mod
cp go.sum current.sum
go mod edit -modfile=current.mod -replace "$mod=$root"
mkdir consumer
cp "$here/testdata/migration_test.go" consumer/
go test -v -count=1 -modfile=current.mod ./consumer
