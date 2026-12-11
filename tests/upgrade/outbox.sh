#!/usr/bin/env bash
# Run each worker in a separate process against the same on-disk outbox.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
cd "$work"
mod=github.com/franchb/lean-go-fsm
baseline=v0.1.0-alpha.14
go mod init example.org/outbox-upgrade
go get "$mod/examples/upload/durable@$baseline"
cp "$here/testdata/outbox_test.go" .
go test -count=1 -v -run '^TestWriteOldOutbox$' .
cp go.mod candidate.mod
cp go.sum candidate.sum
case $# in
  0) go mod edit -modfile=candidate.mod -replace "$mod=$root" ;;
  1) go get -modfile=candidate.mod "$mod/examples/upload/durable@$1" ;;
  *) echo 'usage: outbox.sh [candidate-release-tag]' >&2; exit 2 ;;
esac
go test -modfile=candidate.mod -count=1 -v -run '^TestDeliverAfterUpgrade$' .
go test -count=1 -v -run '^TestOldWorkerRejectsNewPayload$' .
go test -modfile=candidate.mod -count=1 -v -run '^TestResumeNewOutbox$' .

# Seed both actions at version 5 with the published alpha.21 writer. Its
# recorded park occurrence must also be usable by the upgraded worker.
mkdir alpha21
cd alpha21
cp "$here/testdata/outbox_test.go" "$here/testdata/parked_outbox_test.go" .
go mod init example.org/leased-outbox-upgrade
go get "$mod/examples/upload/durable@v0.1.0-alpha.21"
go test -count=1 -run '^TestWriteOldOutbox$' .
go test -count=1 -run '^TestDeliverAfterUpgrade$' .
go test -count=1 -run '^TestParkBeforeUpgrade$' .
go test -modfile=../candidate.mod -count=1 -v -run '^TestRequeueAfterUpgrade$' .
go test -count=1 -run '^TestWriteLegacyCommandReceipt$' .
go test -modfile=../candidate.mod -count=1 -v -run '^TestRecoverLegacyCommandReceipt$' .
