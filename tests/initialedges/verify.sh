#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$root" && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp "$root"/tests/initialedges/{go.mod,job_test.go,wildcard_test.go} "$work"
cp -R "$root/examples/initialedges" "$work/model"
cp -R "$root/examples/wildcard" "$work/wildcard"
cd "$work"
# Use the companion modules from the same upstream tag as the reference interpreter.
upstream=${STATEFORWARD_CHECKOUT:-$work/upstream}
if [[ -z ${STATEFORWARD_CHECKOUT:-} ]]; then
  git clone -q --depth 1 --branch v1.4.1 https://github.com/stateforward/hsm.go.git "$upstream"
fi
test "$(git -C "$upstream" rev-parse HEAD)" = 0af7a82ea0bfad99f34742c31e203f16378ec11f
go mod edit -replace "github.com/stateforward/hsm.go=$upstream" \
  -replace "github.com/stateforward/hsm.go/kind=$upstream/kind" \
  -replace "github.com/stateforward/hsm.go/muid=$upstream/muid"
./lean-go-fsm gen model/source/Job.lean -o machine
./lean-go-fsm gen wildcard/source/Protocol.lean -o protocol
go test -count=1 -v .
