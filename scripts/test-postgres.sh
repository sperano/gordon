#!/bin/sh
# Run the Go checks against a throwaway Postgres server: initdb and pg_ctl
# from PATH (or PG_BIN), a temporary data directory and Unix socket, removed
# on exit. Extra arguments go to `go test` (default ./...); a -timeout among
# them overrides the default below.
set -eu

# go test's per-package timeout: a slow machine reports its failures
# instead of go test's 10-minute panic.
default_timeout=30m
# The server is thrown away, so nothing it writes need survive a crash:
# without fsync a commit or a CREATE DATABASE's checkpoint costs no disk
# flush, which on a container's overlay filesystem is most of the suite's
# time.
server_opts="-c fsync=off -c synchronous_commit=off -c full_page_writes=off"
# A tmpfs, when there is one with this much room (KiB; a full run peaks
# near 100 MiB), holds the data directory: it also saves the filesystem's
# write cost, about a fifth of the suite's time in a Linux container.
tmpfs_dir=/dev/shm
tmpfs_min_free_kib=524288

# temp_dir makes the server's directory (data, socket and log): on the
# tmpfs when it is writable and large enough, else in the default
# temporary directory.
temp_dir() {
	if [ -d "$tmpfs_dir" ] && [ -w "$tmpfs_dir" ]; then
		free=$(df -Pk "$tmpfs_dir" 2>/dev/null | awk 'NR == 2 { print $4 }')
		if [ "${free:-0}" -ge "$tmpfs_min_free_kib" ] && mktemp -d "$tmpfs_dir/gordon-pg.XXXXXX"; then
			return
		fi
	fi
	mktemp -d
}

bin=${PG_BIN:-}
initdb=${bin:+$bin/}initdb
pg_ctl=${bin:+$bin/}pg_ctl
dir=$(temp_dir)
port=${PG_PORT:-54329}
cleanup() { "$pg_ctl" -D "$dir/data" -m immediate stop >/dev/null 2>&1 || true; rm -rf "$dir"; }
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
# UTF8 as the shared Postgres: jsonb refuses \u escapes above 007F otherwise.
"$initdb" -D "$dir/data" -U postgres -A trust -E UTF8 --no-locale >/dev/null
"$pg_ctl" -D "$dir/data" -o "-p $port -k $dir -c listen_addresses='' $server_opts" -l "$dir/log" -w start >/dev/null
export GORDON_TEST_DATABASE_URL="postgres://postgres@/postgres?host=$dir&port=$port&sslmode=disable"
go build ./...
go vet ./...
if [ $# -eq 0 ]; then set -- ./...; fi
# go test keeps the last -timeout it is given: the caller's wins.
go test -timeout "$default_timeout" "$@"
