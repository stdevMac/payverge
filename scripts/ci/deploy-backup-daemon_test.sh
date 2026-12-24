#!/usr/bin/env bash
# When deploy/backup/backup.sh's daemon takes a set at start: with no set yet,
# and when BACKUP_TIME passed since the last run (the server was off then). A
# run recorded since, good or failed, is not repeated, so a container that
# keeps restarting takes no extra sets. Hermetic: the PostgreSQL tools are
# stubs. scripts/ci/deploy-backup_test.sh covers the sets themselves.
#
# Usage: scripts/ci/deploy-backup-daemon_test.sh
# shellcheck disable=SC2015 # `[[ ... ]] && pass || fail` is the assertion style of these tests
# shellcheck disable=SC2016 # the stubs expand their own arguments
set -Eeuo pipefail

REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
WORK=$(mktemp -d "${TMPDIR:-/tmp}/payverge-backup-daemon-test.XXXXXX")
daemon=""
cleanup() {
	[[ -z $daemon ]] || kill "$daemon" 2>/dev/null || true
	rm -rf "$WORK"
}
trap cleanup EXIT

failures=0
pass() { printf 'ok   - %s\n' "$*"; }
fail() {
	printf 'FAIL - %s\n' "$*" >&2
	failures=$((failures + 1))
}

STUBS=$WORK/bin
mkdir -p "$STUBS" "$WORK/storage"
cat >"$STUBS/pg_dump" <<'STUB'
#!/bin/sh
for arg in "$@"; do
	case $arg in --file=*) echo dump >"${arg#--file=}" ;; esac
done
STUB
printf '#!/bin/sh\nexit 0\n' >"$STUBS/pg_restore"
# The schema is there after STUB_PG_DOWN calls (Postgres still starting).
cat >"$STUBS/psql" <<'STUB'
#!/bin/sh
echo call >>"$STUB_PSQL_CALLS"
[ "$(wc -l <"$STUB_PSQL_CALLS")" -gt "${STUB_PG_DOWN:-0}" ] || exit 2
echo t
STUB
# Only wait_for_schema's 10-second waits are skipped.
printf '#!/bin/sh\n[ "$1" != 10 ] || exit 0\nexec /bin/sleep "$1"\n' >"$STUBS/sleep"
command -v sha256sum >/dev/null 2>&1 || printf '#!/bin/sh\nexec shasum -a 256 "$@"\n' >"$STUBS/sha256sum"
chmod +x "$STUBS"/*

now=$(date -u +%s)
clock() { # clock MINUTES: the UTC time of day that many minutes from now
	local m=$(((now / 60 + $1 + 1440) % 1440))
	printf '%02d:%02d' $((m / 60)) $((m % 60))
}

# start_daemon NAME STATUS BACKUP_TIME [VAR=VALUE...]: run the daemon over one
# existing old set until it sleeps; $sets is then the number of new sets.
start_daemon() {
	local root=$WORK/$1 status=$2 at=$3 i
	shift 3
	mkdir -p "$root/daily/20260101T000000Z"
	[[ -z $status ]] || printf '%s\n' "$status" >"$root/.status"
	: >"$WORK/out"
	: >"$WORK/psql"
	env PATH="$STUBS:$PATH" BACKUP_ROOT="$root" STORAGE_SRC="$WORK/storage" MINIO_SRC="$WORK/none" \
		PGDATABASE=payverge PGUSER=payverge PGHOST=stub TZ=UTC BACKUP_TIME="$at" STUB_PSQL_CALLS="$WORK/psql" "$@" \
		sh "$REPO/deploy/backup/backup.sh" daemon >"$WORK/out" 2>&1 &
	daemon=$!
	for ((i = 0; i < 300; i++)); do
		! grep -q 'next backup in' "$WORK/out" || break
		kill -0 "$daemon" 2>/dev/null || break
		sleep 0.1
	done
	grep -q 'next backup in' "$WORK/out" || {
		fail "$(basename "$root"): the daemon did not reach its schedule"
		sed 's/^/    | /' "$WORK/out" >&2
	}
	kill "$daemon" 2>/dev/null || true
	wait "$daemon" 2>/dev/null || true
	daemon=""
	sets=$(($(find "$root/daily" -mindepth 1 -maxdepth 1 | wc -l) - 1))
}
expect_recorded() { # expect_recorded NAME CASE: .status says ok, written by this run
	local state at
	read -r state at <"$WORK/$2/.status"
	[[ $state == ok && $at -ge $now ]] && pass "$1" || fail "$1: $state $at"
}
expect_sets() { # expect_sets NAME WANT
	[[ $sets == "$2" ]] && pass "$1" || {
		fail "$1: $sets new set(s), want $2"
		sed 's/^/    | /' "$WORK/out" >&2
	}
}

start_daemon missed "ok $((now - 23 * 3600))" "$(clock 120)"
expect_sets "last set before the last BACKUP_TIME: taken at start" 1
expect_recorded "the caught-up run is recorded" missed
start_daemon restarted "ok $((now - 60))" "$(clock 120)"
expect_sets "a set since then: not repeated" 0
start_daemon day-old "ok $((now - 21 * 3600))" "$(clock 120)"
expect_sets "nothing due yet: not taken" 0
# Opened a few minutes earlier than yesterday: less than 24 hours, still due.
start_daemon opened-earlier "ok $((now - 23 * 3600 - 3000))" "$(clock -60)"
expect_sets "less than a day old but due: taken" 1
start_daemon failed-since "failed $((now - 1800))" "$(clock -60)"
expect_sets "a failed attempt since then: not retried on every restart" 0
start_daemon failed-before "failed $((now - 7200))" "$(clock -60)"
expect_sets "a failed attempt before it: taken" 1
start_daemon upgraded "" "$(clock -60)"
expect_sets "sets but no status file: waits for BACKUP_TIME" 0
start_daemon unreadable "garbage" "$(clock -60)"
expect_sets "unreadable status: taken" 1
start_daemon pg-starting "ok $((now - 23 * 3600))" "$(clock 120)" STUB_PG_DOWN=3
expect_sets "Postgres still starting: waits, then takes it" 1
expect_recorded "Postgres still starting: recorded ok" pg-starting

if ((failures > 0)); then
	printf '\ndeploy-backup-daemon: %d check(s) failed\n' "$failures" >&2
	exit 1
fi
printf '\ndeploy-backup-daemon: all checks passed\n'
