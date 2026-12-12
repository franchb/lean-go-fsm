#!/usr/bin/env bash
# Exercise real row locks in a new, private, socket-only PostgreSQL cluster.
set -euo pipefail
cd "$(dirname "$0")"
bin=${PG_BINDIR:-$(pg_config --bindir)}
root=$(mktemp -d /tmp/lean-go-fsm-pg.XXXXXXXX)
"$bin/initdb" -D "$root/db" -U test --auth-local=trust --auth-host=reject --no-locale -E UTF8 > "$root/init.log"
"$bin/pg_ctl" -D "$root/db" -o "-c listen_addresses='' -k $root" -l "$root/server.log" -w start
trap '"$bin/pg_ctl" -D "$root/db" -m fast -w stop && rm -rf -- "$root"' EXIT
export FSM_POSTGRES_DSN="host=$root user=test dbname=postgres sslmode=disable"
go vet ./...
go test -race -count=1 -v ./...
