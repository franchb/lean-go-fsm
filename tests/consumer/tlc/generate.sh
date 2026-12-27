#!/usr/bin/env bash
set -euo pipefail
# Set TLA2TOOLS_JAR to the absolute path of the verified TLC jar in docs/tlc.md.
here=$(cd "$(dirname "$0")" && pwd)
out=${1:-"$here/testdata/reservation.json"}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp "$here"/testdata/Reservation.{tla,cfg} "$work"
(
    cd "$work"
    # -invlevel generates a trace by intentionally failing an invariant at state 4.
    status=0
    java -cp "${TLA2TOOLS_JAR:?}" tlc2.TLC -workers 1 -noGenerateSpecTE \
        -invlevel 4 -dumpTrace json reservation.json Reservation || status=$?
    test "$status" = 12
    test -s reservation.json
)
cp "$work/reservation.json" "$out"
