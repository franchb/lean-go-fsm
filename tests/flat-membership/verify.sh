#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
cd "$root"
go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm
"$work/lean-go-fsm" import-go "$here/parcel.json" -o "$work/plain/model"

# Keep all proofs and source declarations identical. Only expose membership.
mkdir "$work/member"
cp -R "$work/plain/model" "$work/member/"
jq '.roots += [(.module + ".inState")]' "$work/plain/model/proof-contract.json" > "$work/member/model/proof-contract.json"

# Evaluate the very same Lean source independently of extraction.
lake build LeanGoFsm
source_dir=$work/member/model/source
lake env lean -R "$source_dir" -o "$work/GoParcel.olean" "$source_dir/GoParcel.lean"
LEAN_PATH="$work${LEAN_PATH:+:$LEAN_PATH}" lake env lean --run "$here/Membership.lean" > "$work/member/membership.tsv"
cp "$here/membership_test.go" "$work/member/"

for variant in plain member; do
  cd "$work/$variant"
  cp "$here"/{go.mod,parcel_test.go} .
  go mod edit -replace "github.com/franchb/lean-go-fsm=$root"
  source_file=model/source/GoParcel.lean
  "$work/lean-go-fsm" gen --snapshot=none "$source_file" -o machine
  if grep -E '^(type StartupRunner |func (ExecuteStart|StageStart)\()' machine/*.go; then
    echo "unexpected chart startup API in $variant" >&2
    exit 1
  fi
  "$work/lean-go-fsm" fixtures --complete "$source_file" > singles.json
  "$work/lean-go-fsm" fixtures --two-commands "$source_file" > pairs.json
  go vet ./...
  go test -race -count=1 ./...
done
cd "$work"
if grep -E '^(type Node |func InState\()' plain/machine/*.go; then
  echo "unexpected membership export in plain package" >&2
  exit 1
fi
jq -e '.cases | length == 12' plain/singles.json >/dev/null
jq -e '.cases | length == 36' plain/pairs.json >/dev/null
diff -u plain/singles.json member/singles.json
diff -u plain/pairs.json member/pairs.json
