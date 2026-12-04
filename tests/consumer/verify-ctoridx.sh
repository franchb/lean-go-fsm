#!/usr/bin/env bash
# Exercise both sides of the source audit through an installed consumer CLI.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
export GOBIN="$work/bin"
case $# in
  0) (cd "$root" && go install ./cmd/lean-go-fsm) ;;
  1) go install "github.com/franchb/lean-go-fsm/cmd/lean-go-fsm@$1" ;;
  *) echo 'usage: verify-ctoridx.sh [release-tag]' >&2; exit 2 ;;
esac
cd "$work"
go mod init example.org/ctoridx
cp -R "$root/examples/upload/source" "$root/examples/upload/proof" .
chmod -R u+w source
jq '.roots += ["Upload.selectToken"]' "$root/examples/upload/proof-contract.json" > proof-contract.json
cat >> source/Upload.lean <<'LEAN'

def Upload.selectToken (a : Upload.Action) (old fresh : UInt64) : UInt64 :=
  match a with | .CancelTimer => old | _ => fresh
LEAN

if "$GOBIN/lean-go-fsm" gen source/Upload.lean -o machine > rejected.log 2>&1; then
  echo 'expected the source audit to reject the sparse match' >&2
  exit 1
fi
if ! grep -Fq 'Upload.Action.ctorIdx' rejected.log ||
   ! grep -Fq 'set_option backward.match.sparseCases false in' rejected.log; then
  cat rejected.log >&2
  exit 1
fi
test ! -e machine
sed -i '/^def Upload.selectToken/i set_option backward.match.sparseCases false in' source/Upload.lean
"$GOBIN/lean-go-fsm" gen source/Upload.lean -o machine
jq -e '.status == "completed" and (.roots | index("Upload.selectToken") != null)' machine/machine.validation.json >/dev/null
go test ./machine/...
