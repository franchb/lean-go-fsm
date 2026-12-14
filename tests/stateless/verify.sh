#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp "$here"/labels{,_test}.go "$work/"
export GOWORK=off
(cd "$here/../.." && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp "$here"/{go.mod,go.sum,dynamic.go,dynamic_test.go,boundaries_test.go,link.go,link_test.go,guarded.go,guarded_test.go} "$work/"
cd "$work"
export PATH="$work:$PATH"
lean-go-fsm guard-fixtures dynamic.go Triage > boundaries.json
go generate ./...
go test -count=1 -v ./...

# Change just the generated classifier's 200 boundary. The independent Go
# factory keeps its original selector, so the first differing score is 199.
generated=triage/internal/native/functions.go
sed -i 's/uint8(200)/uint8(199)/g' "$generated"
if go test -count=1 -run '^TestDynamicTriage$/^triage$/^score$' . >mutation.log 2>&1; then
  echo 'dynamic selector boundary mutation went undetected' >&2
  exit 1
fi
grep -F 'byte 199: upstream leaf=queued' mutation.log

# Exercise the CLI failure path, including its source location and unpublished output.
reject() {
  local source=$1 factory=$2 reason=$3
  if lean-go-fsm import-stateless "$source" "$factory" -o rejected-model >rejected.log 2>&1; then
    echo "import unexpectedly accepted $source" >&2
    exit 1
  fi
  grep -E ":[0-9]+:[0-9]+: $factory: " rejected.log | grep -F "$reason"
  test ! -e rejected-model
}

sed 's/return "escalated", nil/return "escalated", context.Canceled/' dynamic.go > errored.go
reject errored.go Triage 'selector error result must be nil'
sed 's/return "pipe", nil/return "absent", nil/' dynamic.go > absent.go
reject absent.go Triage 'unknown selector destination "absent"'
sed 's/InitialTransition("negotiating")/InitialTransition("hello")/' link.go > grandchild.go
reject grandchild.go NewLink 'initial target "hello" must be an immediate child of "connected"'
sed 's/\.InitialTransition("hello")//' link.go > incomplete.go
reject incomplete.go NewLink 'cannot enter "connected": "negotiating" is a composite without an initial child'

# At byte 2 this added ignore conflicts with the child's score permit.
sed '/return sm/i\  review.Ignore("score", func(_ context.Context, args ...any) bool { return args[0].(byte) <= 2 })' guarded.go > overlap.go
reject overlap.go Routing 'duplicate declaration for "review" on "score" at byte 2'

# A package type named byte changes interface equality with the literal 2.
mkdir shadowed
cp guarded.go shadowed/
printf 'package link\ntype byte = interface{}\n' > shadowed/types.go
reject shadowed/guarded.go Routing 'expected predeclared byte; shadowed by type at shadowed/types.go:'
