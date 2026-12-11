#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp "$here"/labels{,_test}.go "$work/"
export GOWORK=off
(cd "$here/../.." && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp "$here"/{go.mod,go.sum,dynamic.go,link.go,link_test.go,guarded.go,guarded_test.go} "$work/"
cd "$work"
export PATH="$work:$PATH"
go generate ./...
go test -count=1 -v ./...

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

reject dynamic.go DynamicLink 'unsupported configuration method PermitDynamic'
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
