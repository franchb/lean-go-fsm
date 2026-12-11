#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")/reasons" && pwd)
root=$(cd "$here/../../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
upload="$root/examples/upload"
mod=github.com/franchb/lean-go-fsm
(cd "$root" && go build -o "$work/fsm" ./cmd/lean-go-fsm)
cd "$work"
export GOWORK=off
go mod init example.org/reasons
go mod edit -require "$mod@v0.0.0" -replace "$mod=$root"
mkdir -p shared model/{proof,source}
cp "$here/shared.go.tmpl" shared/types.go
cp "$here/reasons_test.go.tmpl" reasons_test.go
cp "$upload/source/UploadChart.lean" model/source/
cp "$here/SingleVersion.lean" model/proof/
jq '.claims = [{"expected":"SingleVersion.preservesDispatch","theorem":"SingleVersion.preserves_dispatch"}]' \
  "$upload/proof-contract.json" > model/proof-contract.json
# Isolate the original reason definitions over the identical ordinary dispatch.
{
  echo 'import Upload'
  echo 'namespace BaselineReasons'
  echo 'open Upload'
  sed -n '/^inductive RejectionReason where/,/^end Upload$/{ /^end Upload$/!p; }' "$upload/source/Upload.lean"
  echo 'end BaselineReasons'
} > BaselineReasons.lean
for version in original renamed changed; do
  stale=StaleAck
  if [[ $version == original ]]; then
    cp "$upload/source/Upload.lean" model/source/
  else
    stale=ExpiredAck
    sed 's/StaleAck/ExpiredAck/g' "$upload/source/Upload.lean" > model/source/Upload.lean
    if [[ $version == changed ]]; then
      sed -i 's/then \.ExpiredAck else \.FutureAck/then .FutureAck else .FutureAck/' model/source/Upload.lean
    fi
  fi
  if [[ $version != renamed ]]; then
    # Preserve a runnable candidate even when its cross-version proof fails.
    ./fsm gen model/source/Upload.lean -o "$version/machine"
  else
    mkdir -p "$version"
  fi
  sed -e "s/^package upload$/package $version/" -e "s|$mod/examples/upload/machine|example.org/reasons/$version/machine|" \
    "$upload/upload.go" > "$version/session.go"
  sed -e "s/VERSION/$version/g" -e "s/STALE/$stale/g" "$here/adapter.go.tmpl" > "$version/adapter.go"
  if [[ $version == original ]]; then continue; fi

  # Both proofs read exactly the policy compiled above. Ordinary control, data and effects
  # share the same source prefix as the baseline.
  diff -u <(sed '/^inductive RejectionReason where/,$d' "$upload/source/Upload.lean") \
          <(sed '/^inductive RejectionReason where/,$d' model/source/Upload.lean)
  mkdir -p "$version/contract"
  cp -R model/. "$version/contract/"
  cp BaselineReasons.lean "$here/"{ReasonComparison,ReasonProofs}.lean "$version/contract/proof/"
  jq '.claims += [{"expected":"ReasonComparison.continuations","theorem":"ReasonProofs.continuations"}]' \
    model/proof-contract.json > "$version/contract/proof-contract.json"
  if [[ $version == changed ]]; then
    cat >> "$version/contract/proof/ReasonComparison.lean" <<'LEAN'
open ReasonComparison in
example : let s : Session := (.AwaitingAckFresh, ⟨42, 8⟩)
  oldReason s (.Ack 42 7) = "stale-ack" ∧ newReason s (.Ack 42 7) = "future-ack" := by decide +kernel
LEAN
  fi
  if [[ $version == renamed ]]; then
    ./fsm gen "$version/contract/source/Upload.lean" -o "$version/machine"
  elif ./fsm gen "$version/contract/source/Upload.lean" -o "$version/checked" > failure.log 2>&1; then
    echo "accepted changed public reason" >&2
    exit 1
  else
    grep -F 'error: ReasonProofs.lean' failure.log | grep -F 'unsolved goals'
    test ! -e "$version/checked"
  fi
done
go test -v -count=1 .
