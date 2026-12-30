#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$root" && go build -o "$work/fsm" ./cmd/lean-go-fsm)
cp -R "$here"/{go.mod,*.go,model,phases.json,testdata} "$work/"
cd "$work"
go mod edit -replace "github.com/franchb/lean-go-fsm=$root"
source=source/Revocation.lean
./fsm add-executor "model/$source" phases.json -o augmented/
diff -ru "$here/model" model
cmp -n "$(wc -c < "model/$source")" "model/$source" "augmented/$source"
for file in model/proof/*.lean; do cmp "$file" "augmented/proof/$(basename "$file")"; done
./fsm gen --snapshot=none "augmented/$source" -o machine

# Check both sides of all eight independently named pairs, plus exactly
# the executor claims. Bind them to this source, contract and manifest.
evidence=machine/proof-evidence.json
manifest=machine/internal/native/manifest.json
sha() { sha256sum "$1" | cut -d' ' -f1; }
jq -e --slurpfile api "$manifest" --slurpfile spec augmented/proof-contract.json \
  --arg manifest "$(sha "$manifest")" --arg specHash "$(sha augmented/proof-contract.json)" \
  --arg runtime "$(sha "augmented/$source")" '
  .module == "Revocation" and .module == $api[0].program.module and
  .generated_manifest_sha256 == $manifest and .contract_sha256 == $specHash and
  .roots == $api[0].program.roots and .roots == ($spec[0].roots | sort) and
  .project_inputs["source/Revocation.lean"] == $runtime and
  $api[0].program.inputs["source/Revocation.lean"] == $runtime and
  (.claims | length) == 27' "$evidence"
for file in augmented/proof/*.lean; do
  test "$(jq -r --arg name "${file#augmented/}" '.project_inputs[$name]' "$evidence")" = "$(sha "$file")"
done
jq -r '.claims[] | [.name,.expected] | join(" ")' "$evidence" | LC_ALL=C sort > observed
LC_ALL=C sort testdata/claims.txt | diff -u - observed
for mode in complete two-commands; do
  ./fsm fixtures "--$mode" "model/$source" > original.json
  file=singles.json
  if [[ $mode == two-commands ]]; then file=pairs.json; fi
  ./fsm fixtures "--$mode" "augmented/$source" > "$file"
  cmp original.json "$file"
done
go vet ./...
go test -race -count=1 ./...
if go build ./testdata/missing.go > missing.log 2>&1; then
  echo 'compiled a consumer without BeginRevocation' >&2
  exit 1
fi
grep -F 'missing method BeginRevocation' missing.log

reject_generation() {
  local model=$1 diagnostic=$2
  if ./fsm gen --snapshot=none "$model/$source" -o "bad-$model" > "$model.log" 2>&1; then
    echo "accepted $model" >&2
    exit 1
  fi
  test ! -e "bad-$model"
  grep -F "$diagnostic" "$model.log" || { tail -40 "$model.log"; exit 1; }
}

# A different proposition and a missing claim are both errors even if the
# corresponding theorem is still available to the Lean compiler.
cp -R augmented weaker
jq '(.claims[] | select(.theorem == "RevocationProofs.dispatchInOrder")).expected =
   "RevocationContract.commitGate"' augmented/proof-contract.json > weaker/proof-contract.json
reject_generation weaker 'executor requires the dispatchInOrder proof of orderedDispatch'
cp -R augmented removed
jq '.claims |= map(select(.theorem != "RevocationProofs.releaseOnCommit"))' \
   augmented/proof-contract.json > removed/proof-contract.json
reject_generation removed 'executor requires the releaseOnCommit proof of commitGate'

# Membership is fine, but never drop real chart paths or initialization.
if ./fsm add-executor "$root/examples/initialedges/source/Job.lean" phases.json -o chart > chart.log 2>&1; then
  echo 'silently converted a chart into a flat executor' >&2
  exit 1
fi
test ! -e chart
grep -F 'add-executor requires flat state membership' chart.log
grep -F 'Job.startResult.actions.toList = []' chart.log

# Names absent from the extraction roots may already exist in Lean.
cp -R model collision
echo 'def Revocation.releaseActions : List Revocation.Action := [.Unshare]' >> "collision/$source"
if ./fsm add-executor "collision/$source" phases.json -o conflicting > collision.log 2>&1; then
  echo 'published duplicate executor declarations' >&2
  exit 1
fi
test ! -e conflicting
grep -F 'add-executor conflicts with existing Lean declaration Revocation.releaseActions' collision.log

# Duplicate an external occurrence *before* deriving the plans. Both calls
# are legal for dispatch. Only the domain rule requires one notification.
cp -R model repeated
sed -i '/Active on Revoke/s/RequestRevocation\]/RequestRevocation, RequestRevocation]/' "repeated/$source"
./fsm add-executor "repeated/$source" phases.json -o duplicate
grep -F '(.cons .RequestRevocation (.cons .RequestRevocation .nil))' "duplicate/$source"
reject_generation duplicate 'error: RevocationProofs.lean:'
grep -F 'List.count Action.RequestRevocation (step State.Active Event.Revoke).snd' duplicate.log

# The generic obligations alone cannot establish the application's rule.
# Verify those obligations separately on the same duplicate runtime.
cp -R duplicate generic
mkdir generic/dispatch
cp generic/proof/RevocationExecutor*.lean generic/dispatch/
jq --slurpfile domain model/proof-contract.json \
  '.proof_dir = "dispatch" | .claims -= $domain[0].claims' \
  duplicate/proof-contract.json > generic/proof-contract.json
./fsm gen --snapshot=none "generic/$source" -o generic-machine
jq -e '(.claims | length) == 19' generic-machine/proof-evidence.json
