#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$root" && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp "$here"/{go.mod,go.sum,signatures.go,signatures_test.go,signature_fixtures_test.go,heartbeat.go,heartbeat_test.go,lifecycle.go,lifecycle_test.go,pulse.go,pulse_test.go} "$work/"
cd "$work"
export PATH="$work:$PATH"
go mod edit -require github.com/franchb/lean-go-fsm@v0.0.0 -replace "github.com/franchb/lean-go-fsm=$root"
lean-go-fsm guard-fixtures signatures.go Review > review.json
go generate ./...
for claim in guard_partition guard_agreement guard_coverage; do
  grep -F "\"name\": \"StatelessReviewProofs.$claim\"" review/proof-evidence.json
done
go test -race -count=1 -v ./...
sed 's/emit("openSocket")/emit(variable)/' lifecycle.go > computed.go
if lean-go-fsm import-stateless computed.go Session -o rejected 2>rejected.log; then
  echo "accepted a computed notification"
  exit 1
fi
grep 'expected a literal UTF-8 string label' rejected.log
test ! -e rejected
