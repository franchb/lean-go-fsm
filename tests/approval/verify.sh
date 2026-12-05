#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$root" && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
export PATH="$work:$PATH"
cd "$work"
cp "$here"/{go.mod,handler.go,handler_test.go} .
cp -R "$root/examples/approval" model
source_file=model/source/Approval.lean

reject() {
  sed "$1" "$root/examples/approval/source/Approval.lean" > "$source_file"
  if go generate ./... > rejection.log 2>&1; then
    echo "unexpectedly generated an invalid approval table" >&2
    exit 1
  fi
  if ! grep -F "$2" rejection.log; then
    cat rejection.log >&2
    exit 1
  fi
  test ! -e machine
}

reject 's/review if score < 70/review if score ≤ 70/' 'overlap at score=70 (review, approve)'
reject 's/approve if 70 ≤ score/approve if 70 < score/' 'gap at score=70'
cp "$root/examples/approval/source/Approval.lean" "$source_file"
go generate ./...
go test -count=1 -v ./...
