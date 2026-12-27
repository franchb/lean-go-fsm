#!/usr/bin/env bash
# Exercise only public packages from the exact published tag.
set -euo pipefail
if [[ $# != 1 || ! $1 =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?$ ]]; then
  echo 'usage: release.sh <published-version-tag>' >&2
  exit 2
fi
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp "$root"/tests/consumer/checkpoint/*_test.go "$work/"
cd "$work"
export GOWORK=off GOFLAGS=
mod=github.com/franchb/lean-go-fsm
go mod init example.org/checkpoint-consumer
go get "$mod/checkpoint@$1" "$mod/fsmtest@$1"
test "$(go list -m -f '{{.Version}}' "$mod")" = "$1"
test -z "$(go list -m -f '{{if .Replace}}{{.Path}}{{end}}' all)"
go test -mod=readonly -race -count=1 -v .
