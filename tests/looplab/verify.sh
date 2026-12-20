#!/usr/bin/env bash
# Build the importer, then use only its installed CLI from a separate Go module.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$here/../.." && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
cp "$here"/{go.mod,go.sum,async.go,async_test.go,door.go,door_test.go,hooks.go,hooks_test.go,veto.go,veto_test.go} "$work/"
cd "$work"
PATH="$work:$PATH" go generate ./...
go test -count=1 -v ./...

sed 's/emit("afterOpen")/panic("unexpected side effect")/' hooks.go > invalid.go
if "$work/lean-go-fsm" import-looplab invalid.go NewGate -o invalidmodel > failure.log 2>&1; then
  echo 'imported an unsupported callback' >&2
  exit 1
fi
grep -q 'notification callback' failure.log
test ! -e invalidmodel

# A mutable error, another argument index, and conditional asynchronous callbacks are outside
# the imported protocol. Rejections leave no partially staged model behind.
for change in 's/errors.New("locked")/dynamic/' 's/Args\[0\]/Args[1]/' 's/e.Cancel(errors.New("locked"))/e.Async()/'; do
  sed "$change" veto.go > invalid.go
  if ./lean-go-fsm import-looplab invalid.go NewRelease -o invalidveto > failure.log 2>&1; then
    echo "imported unsupported veto body" >&2
    exit 1
  fi
  grep -F 'Boolean e.Args[0] veto' failure.log
  test ! -e invalidveto
done

# The two specific outcomes cover the entire state/event/Boolean domain.
cat > total.go <<'GO'
package door
import ("context"; "errors"; "github.com/looplab/fsm")
func Total() *fsm.FSM {
  return fsm.NewFSM("ready",fsm.Events{{Name:"wait",Src:[]string{"ready"},Dst:"ready"}},fsm.Callbacks{
    "before_wait":func(_ context.Context,e *fsm.Event){if e.Args[0].(bool){e.Cancel(errors.New("locked"))}},
    "before_event":func(_ context.Context,e *fsm.Event){if !e.Args[0].(bool){e.Cancel(errors.New("held"))}},
  })
}
GO
./lean-go-fsm import-looplab total.go Total -o totalmodel
./lean-go-fsm gen totalmodel/source/LooplabTotal.lean -o totalmachine
go test ./totalmachine/...
