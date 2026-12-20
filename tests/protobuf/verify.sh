#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off

cd "$root"
go list -deps ./fsmtest/... > "$work/deps"
if grep -F 'google.golang.org/protobuf' "$work/deps"; then
  echo "The Go conformance runner must remain independent of Protobuf" >&2
  exit 1
fi

cd "$here"
cp -R go.mod go.sum cmd "$work/"
mkdir "$work/wire"
cp wire/order.proto "$work/wire/"
cd "$work"
go mod edit -replace "github.com/franchb/lean-go-fsm=$root"
export PATH="$work/bin:$PATH"
if [[ $(protoc --version 2>/dev/null || true) != "libprotoc 36.2" ]]; then
  if [[ $(uname -sm) != "Linux x86_64" ]]; then
    echo "Install protoc 36.2 to reproduce the generated bindings" >&2
    exit 1
  fi
  curl --fail --location --retry 3 https://github.com/protocolbuffers/protobuf/releases/download/v36.2/protoc-36.2-linux-x86_64.zip -o protoc.zip
  echo "121f6c7afe1d4d0e3ea6aab9432038599250134cbf4474cb1167d2c7decd4278  protoc.zip" | sha256sum --check
  unzip -q protoc.zip bin/protoc
fi
go build -o bin/protoc-gen-go google.golang.org/protobuf/cmd/protoc-gen-go
protoc --go_out=. --go_opt=paths=source_relative wire/order.proto
diff -u "$here/wire/order.pb.go" wire/order.pb.go
go run ./cmd/gen
diff -u "$here/mapping.go" mapping.go

# Changing the schema alone must fail generation even for a new alias.
for number in 6 1; do
  sed "s/EVENT_REFUND = 5;/& EVENT_NEW = $number;/" "$here/wire/order.proto" > wire/order.proto
  protoc --go_out=. --go_opt=paths=source_relative wire/order.proto
  if go run ./cmd/gen > rejection.log 2>&1; then
    echo "generated a mapping with EVENT_NEW missing" >&2
    exit 1
  fi
  grep -F 'unmapped names: EVENT_NEW' rejection.log || { cat rejection.log >&2; exit 1; }
  diff -u "$here/mapping.go" mapping.go
done

cd "$here"
go vet ./...
go test -race -count=1 ./...
