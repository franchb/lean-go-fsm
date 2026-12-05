#!/usr/bin/env bash
# Exercise generated packages on both sides of a guard-only upgrade.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
mod=github.com/franchb/lean-go-fsm
check_effects=false
if [[ ${1:-} == --effects ]]; then
  check_effects=true
  shift
fi
cd "$work"
go mod init example.org/typed-upgrade
if [[ $# -eq 0 ]]; then
  (cd "$root" && go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm)
  go mod edit -require "$mod@v0.0.0" -replace "$mod=$root"
elif [[ $# -eq 1 ]]; then
  GOBIN="$work" go install "$mod/cmd/lean-go-fsm@$1"
  go get "$mod/replay@$1"
else
  echo "usage: typed.sh [--effects] [release-tag]" >&2
  exit 2
fi

baseline=v0.1.0-alpha.12
go mod download "$mod@$baseline"
old=$(go list -m -f '{{.Dir}}' "$mod@$baseline")/examples/upload
mkdir guarded
cp -R "$old/source" "$old/proof" "$old/proof-contract.json" guarded/
chmod -R u+w guarded
(cd guarded && git apply "$here/testdata/part-range.patch")

for version in baseline candidate; do
  source_dir="$old"
  if [[ $version == candidate ]]; then source_dir=guarded; fi
  ./lean-go-fsm gen "$source_dir/source/Upload.lean" -o "$version/machine"
  ./lean-go-fsm export "$source_dir/source/Upload.lean" > "$version.json"
  sed "s|$mod/examples/upload/machine|example.org/typed-upgrade/$version/machine|" "$old/upload.go" > "$version/upload.go"
done
cmp baseline.json candidate.json
./lean-go-fsm diff --witness baseline.json candidate.json > witness.json
cp "$here/testdata/typed_test.go" .
go test -v -count=1 .

if [[ $check_effects == false ]]; then exit 0; fi
# Use the released single-version contract to generate the intentionally incompatible worker.
effect_baseline=v0.1.0-alpha.22
go mod download "$mod@$effect_baseline"
released=$(go list -m -f '{{.Dir}}' "$mod@$effect_baseline")/examples/upload
mkdir effect-model
cp -R "$released/source" "$released/proof" "$released/proof-contract.json" effect-model/
chmod -R u+w effect-model
(cd effect-model && git apply "$here/testdata/effect-argument.patch")
./lean-go-fsm gen effect-model/source/Upload.lean -o revised/machine
sed "s|$mod/examples/upload/machine|example.org/typed-upgrade/revised/machine|" "$released/upload.go" > revised/upload.go
mkdir effecttest
cp "$here/testdata/effects_test.go" effecttest/
go test -v -count=1 ./effecttest
