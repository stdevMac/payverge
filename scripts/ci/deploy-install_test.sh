#!/usr/bin/env bash
# shellcheck disable=SC2015 # `[[ ... ]] && pass || fail` is the assertion style of this file
# Hermetic test of deploy/install.sh: no Docker daemon, no network.
#
# A stub `docker` (and curl, getent, host, ss, lsof) on PATH records every
# call and answers from environment variables, and install.sh runs in place
# in a throwaway copy of the repository layout (deploy/ next to a
# backend/Dockerfile). Covered:
#
#   - a failing `docker compose up -d` stops with the reason and the service
#     state, not silently;
#   - any other failing command is named by the ERR trap;
#   - a domain that does not resolve yet is a warning, not an exit;
#   - the generated admin password is shown and removed from .env only when
#     the backend says it created (or took over) the account; refused,
#     ignored and unknown outcomes are handled without losing the password;
#   - an upgrade of an existing database takes a backup set first, with the
#     installed version, and changes nothing when that backup fails; it then
#     prints that exact set and the commands that restore it. When the
#     installed files predate PostgreSQL 18, the rollback is the old files,
#     not a restore;
#   - an install whose data is still PostgreSQL 15 (the db volume, checked
#     with postgres/pg18-guard.sh) stops before `up -d` and names
#     ./upgrade-postgres.sh;
#   - a re-run recreates caddy after `up -d` so a replaced Caddyfile is
#     loaded (a fresh install does not need to);
#   - BACKUP_UID/BACKUP_GID are written for a non-root installer;
#   - with TLS_TERMINATION=proxy (another web server in front), the installer
#     checks Caddy over plain HTTP on HTTP_PORT (which may carry a bind
#     address), skips the certificate hints and says where to forward, and
#     refuses HTTP_PORT/HTTPS_PORT without a bind address (they would publish
#     plain HTTP on every interface, around the proxy);
#   - --dry-run fails without an admin email and gives up on a hung daemon;
#   - TRUSTED_PROXY_CIDRS must be space-separated IPs/CIDRs no broader than /8 (IPv4) or /16 (IPv6);
#   - a localhost trial publishes Caddy on 127.0.0.1 only, --http-port and
#     --https-port take ADDR:PORT, and COMPOSE_PROJECT_NAME is kept in .env;
#   - an in-place install with no --version pins PAYVERGE_VERSION to the
#     newest release (the curl stub's v9.8.7), never latest; --build pins
#     local and does not call releases/latest. With no published release,
#     a clone is told to use --build or --version (not to clone again), and
#     --dry-run warns that a real run would stop;
#   - the public check probes the frontend (/) through Caddy as well as
#     /api/v1/health/live. A failing frontend probe still prints the summary
#     and the admin password under a "not answering yet" heading (never
#     "Payverge is running"), then exits non-zero. Probes that pass leave the
#     fresh-install cases at exit 0;
#   - a port another program holds stops a first install before .env is
#     written (so a rerun can pass other ports); with an .env the warning names
#     the keys to edit. Only the ports this install's own Caddy publishes are
#     exempt, and an IPv6-only listener does not block an IPv4 bind address;
#   - --force keeps an ADMIN_PASSWORD still in .env (a generated one was never
#     shown) and COMPOSE_PROJECT_NAME;
#   - --force writes the carried secrets back with their quotes, and keeps a
#     source install building from source;
#   - .env values are read as compose reads them (inline comments, spaces at
#     the end, Windows line ends, "export KEY=v", "KEY =v", "KEY: v" and
#     indented lines), and a setting that is refused is refused
#     before the backup, the new files and the new version;
#   - an older --version is refused before anything changes, except with
#     --allow-downgrade or after PAYVERGE_VERSION was set back by hand;
#   - a version that cannot run on the database is refused with every flag,
#     before anything is stopped, with the commands of the restore;
#   - a symlinked .env stays a link, and its target gets the new version;
#   - a trial or internal-CA name withdraws HSTS (HSTS_POLICY=max-age=0); a
#     public domain keeps the compose default;
#   - a release download (install.sh outside a checkout) verifies SHA256SUMS
#     with cosign when the stub is on PATH: a passing verify-blob proceeds,
#     a failing one installs nothing, and --require-signature with no cosign
#     exits before any download;
#   - an install that lives in another directory is named before anything is
#     downloaded, and deleting its data is never suggested;
#   - under umask 077 the shipped files stay readable for the containers;
#   - a Caddy that keeps stopping is reported as Caddy, with its log;
#   - --check changes nothing, prints one line per item with the next step
#     for a problem, and exits non-zero then;
#   - a version that was never published stops before the backup;
#   - an unsupported CPU type or a nearly full disk stops a first install, a
#     small server is a warning, and what cannot be read is skipped;
#   - without Docker the message links the page for this distribution;
#   - at the prompts (a real terminal, through python3's pty) a typo is asked
#     again, and domain and email are confirmed once.
#
# Usage: scripts/ci/deploy-install_test.sh
set -Eeuo pipefail

REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
WORK=$(mktemp -d "${TMPDIR:-/tmp}/payverge-install-test.XXXXXX")
WORK=$(cd "$WORK" && pwd) # one spelling: macOS puts a double slash in it
trap 'rm -rf "$WORK"' EXIT

failures=0
pass() { printf 'ok   - %s\n' "$*"; }
fail() {
	printf 'FAIL - %s\n' "$*" >&2
	failures=$((failures + 1))
}

# --- stubs ---------------------------------------------------------------------

STUBS=$WORK/bin
mkdir -p "$STUBS"
cat >"$STUBS/docker" <<'EOF'
#!/usr/bin/env bash
# Stub docker. Every call is appended to $STUB_LOG.
printf '%s\n' "$*" >>"$STUB_LOG"
case "$1 $2" in
"compose version") echo "2.29.1"; exit 0 ;;
"info "* | "info")
	# STUB_DOCKER_HANG=1: a wedged daemon that never answers.
	[[ ${STUB_DOCKER_HANG:-0} == 1 ]] && exec sleep 60
	# STUB_ARCH, STUB_MEM (bytes), STUB_DOCKER_ROOT: the server. Empty = unknown.
	case "$*" in
	*Architecture*) echo "${STUB_ARCH-x86_64}" ;;
	*MemTotal*) echo "${STUB_MEM-8000000000}" ;;
	*DockerRootDir*) echo "${STUB_DOCKER_ROOT-/nonexistent/docker}" ;;
	esac
	exit "${STUB_DAEMON_STATUS:-0}"
	;;
"version "*) echo "27.0.0"; exit 0 ;;
"volume ls") [[ ${STUB_DB_VOLUME:-0} == 1 ]] && echo "payverge_db"; exit 0 ;;
# STUB_PROJECT_DIRS: the working_dir labels of the payverge project's containers.
"ps -a") [[ -z ${STUB_PROJECT_DIRS:-} || $* != *"project=payverge "* ]] || printf '%s\n' "$STUB_PROJECT_DIRS"; exit 0 ;;
# STUB_CADDY_PORTS: the Ports column of this project's running Caddy.
"ps "*) [[ -z ${STUB_CADDY_PORTS:-} ]] || printf '%s\n' "$STUB_CADDY_PORTS"; exit 0 ;;
# STUB_OLD_IMAGES=1: the installed version's images are in the local cache.
"image inspect") [[ ${STUB_OLD_IMAGES:-0} == 1 ]]; exit ;;
"image tag") exit 0 ;;
esac
[[ $1 == compose ]] || { echo "stub docker: unexpected: $*" >&2; exit 99; }
shift
case "$*" in
"pull --quiet") exit 0 ;;
"up -d --remove-orphans" | "up -d --build --remove-orphans")
	[[ ${STUB_UP_STATUS:-0} == 0 ]] || echo "Error response from daemon: Bind for 0.0.0.0:443 failed: port is already allocated" >&2
	exit "${STUB_UP_STATUS:-0}"
	;;
"up -d backend") exit 0 ;;
"run --rm --no-deps -T --entrypoint /bin/sh postgres /payverge/pg18-guard.sh check")
	# STUB_PG15=1: the db volume still holds PostgreSQL 15 data, pgdata none.
	# STUB_GUARD_STATUS: any other exit (4 = stale pgdata after a rollback).
	[[ -n ${STUB_GUARD_STATUS:-} ]] && { echo "stub guard: status $STUB_GUARD_STATUS" >&2; exit "$STUB_GUARD_STATUS"; }
	[[ ${STUB_PG15:-0} == 1 ]] && exit 3
	exit 0
	;;
"up -d --force-recreate --no-deps caddy") exit "${STUB_CADDY_STATUS:-0}" ;;
"ps -a") echo "NAME STATE"; echo "payverge-caddy-1 created"; exit 0 ;;
"ps -a --format {{.State}} backend") echo "running"; exit 0 ;;
"ps -a --format {{.State}} caddy") echo "${STUB_CADDY_STATE:-running}"; exit 0 ;;
"config --services")
	# STUB_CONFIG_ERROR: compose refuses the settings.
	[[ -z ${STUB_CONFIG_ERROR:-} ]] || { echo "$STUB_CONFIG_ERROR" >&2; exit 1; }
	echo 'level=warning msg="a warning on stderr is not a service"' >&2
	printf '%s\n' ${STUB_SERVICES:-postgres backend frontend caddy backup}
	exit 0
	;;
'ps -a --format {{.Service}}|{{.State}}|{{.Health}}|{{.ExitCode}}')
	# STUB_ROWS: the containers, one SERVICE|STATE|HEALTH|EXIT per word.
	printf '%s\n' ${STUB_ROWS:-postgres|running|healthy|0 backend|running|healthy|0 frontend|running|healthy|0 caddy|running|healthy|0 backup|running|healthy|0}
	exit 0
	;;
"logs --tail 20") echo "stub: recent logs"; exit 0 ;;
"logs --tail 40 backend") echo "stub: backend logs"; exit 0 ;;
"logs --tail 40 caddy") echo "stub: caddy logs"; exit 0 ;;
"logs --no-log-prefix backend") cat "${STUB_BACKEND_LOG:-/dev/null}"; exit 0 ;;
# STUB_SCHEMA: the migration version of the database. Empty = PostgreSQL is stopped.
"exec -T postgres sh -c psql "*schema_migrations*)
	[[ -n ${STUB_SCHEMA:-} ]] || { echo 'service "postgres" is not running' >&2; exit 1; }
	printf '%s\n' "$STUB_SCHEMA"
	exit 0
	;;
# A Caddy that is not running cannot be used to reach the backend.
# STUB_READY_STATUS=1: the backend is not ready.
"exec -T caddy wget "*) [[ ${STUB_READY_STATUS:-0} == 0 && ${STUB_CADDY_STATE:-running} == running ]]; exit ;;
"run --rm -T backup once")
	# Records the version the backup set would be stamped with.
	echo "backup-version=$(sed -n 's/^PAYVERGE_VERSION=//p' .env | tail -n 1)" >>"$STUB_LOG"
	# What backup.sh logs; STUB_BACKUP_LOG=quiet leaves the set name out.
	if [[ ${STUB_BACKUP_LOG:-} != quiet && ${STUB_BACKUP_STATUS:-0} == 0 ]]; then
		echo "2026-10-03T09:15:00Z backup: set complete: daily/20261003T091500Z (12K)"
	fi
	exit "${STUB_BACKUP_STATUS:-0}"
	;;
esac
echo "stub docker compose: unexpected: $*" >&2
exit 98
EOF
cat >"$STUBS/curl" <<'EOF'
#!/bin/sh
# Logs every call. Prints the newest-release URL when an argument contains
# url_effective (STUB_NO_RELEASE=1: no published release). Exits 22 when an argument matches the glob in STUB_CURL_FAIL
# (default: none). With STUB_CURL_DIR, `curl -o FILE URL` copies
# DIR/$(basename URL) onto FILE (skipped for -o /dev/null). While the file
# STUB_CURL_DROP exists, one call removes it and exits 18 (a cut transfer).
echo "curl $*" >>"$STUB_LOG"
url=
out=
prev=
for arg in "$@"; do
	if [ "$prev" = "-o" ]; then
		out=$arg
	fi
	prev=$arg
	case $arg in
	# STUB_HTTP_CODE: the answer to a "does it exist" request.
	*http_code*) printf '%s' "${STUB_HTTP_CODE:-302}" ;;
	*url_effective*)
		# STUB_NO_RELEASE=1: /releases/latest lands on /releases (none published).
		if [ "${STUB_NO_RELEASE:-0}" = 1 ]; then
			printf '%s\n' "https://github.com/stdevMac/payverge/releases"
		else
			printf '%s\n' "https://github.com/stdevMac/payverge/releases/tag/v9.8.7"
		fi
		;;
	http://* | https://*) url=$arg ;;
	esac
done
if [ -n "${STUB_CURL_DROP:-}" ] && [ -f "$STUB_CURL_DROP" ] && [ "$out" != /dev/null ]; then
	rm -f "$STUB_CURL_DROP"
	exit 18
fi
if [ -n "${STUB_CURL_FAIL:-}" ]; then
	for arg in "$@"; do
		# The variable is a glob on purpose (STUB_CURL_FAIL='https://host:443/').
		# shellcheck disable=SC2254
		case $arg in
		$STUB_CURL_FAIL) exit 22 ;;
		esac
	done
fi
if [ -n "$out" ] && [ "$out" != "/dev/null" ] && [ -n "${STUB_CURL_DIR:-}" ] && [ -n "$url" ]; then
	base=$(basename "$url")
	if [ ! -f "$STUB_CURL_DIR/$base" ]; then
		echo "stub curl: no fixture for $url" >&2
		exit 22
	fi
	cp "$STUB_CURL_DIR/$base" "$out" || exit 22
fi
exit 0
EOF
printf '#!/bin/sh\nexit 2\n' >"$STUBS/getent"
# shellcheck disable=SC2016 # $1 is the stub's own argument, not this script's
printf '#!/bin/sh\necho "Host $1 not found: 3(NXDOMAIN)"\nexit 1\n' >"$STUBS/host"
# STUB_LISTEN: space-separated ADDR:PORT sockets other programs listen on.
cat >"$STUBS/ss" <<'EOF'
#!/bin/sh
for l in ${STUB_LISTEN:-}; do
	[ "$2" != "sport = :${l##*:}" ] || echo "LISTEN 0 511 $l 0.0.0.0:*"
done
exit 0
EOF
printf '#!/bin/sh\nexit 1\n' >"$STUBS/lsof"
# STUB_FREE_KB: free disk space where Docker keeps its data.
cat >"$STUBS/df" <<'EOF'
#!/bin/sh
echo "Filesystem 1024-blocks Used Available Capacity Mounted on"
echo "/dev/stub 100000000 1 ${STUB_FREE_KB:-60000000} 1% /"
EOF
chmod +x "$STUBS"/*

# new_checkout NAME: a fresh copy of deploy/ laid out like a clone.
new_checkout() {
	local dir=$WORK/$1
	mkdir -p "$dir/backend"
	: >"$dir/backend/Dockerfile"
	cp -R "$REPO/deploy" "$dir/deploy"
	rm -f "$dir/deploy/.env"
	rm -rf "$dir/deploy/backups"
	printf '%s' "$dir/deploy"
}

# new_installed NAME: deploy/ with no sibling backend/Dockerfile, so install.sh
# treats itself as an earlier install and downloads a release.
new_installed() {
	local dir=$WORK/$1/deploy
	mkdir -p "$dir"
	cp -R "$REPO/deploy"/. "$dir/"
	rm -f "$dir/.env"
	rm -rf "$dir/backups"
	printf '%s' "$dir"
}

# path_without_cosign: $PATH minus any directory that ships a cosign binary.
path_without_cosign() {
	local tail="" part
	while IFS= read -r part; do
		[[ -n $part && ! -x $part/cosign ]] || continue
		tail=${tail:+$tail:}$part
	done < <(printf '%s\n' "$PATH" | tr ':' '\n')
	printf '%s' "$tail"
}

# release_fixture VERSION DEST: payverge-deploy-<v>.tar.gz (prefix
# payverge-deploy-<v>/), a matching SHA256SUMS and a bundle file.
release_fixture() {
	local v=$1 dest=$2 stage hash
	stage=$WORK/stage-$v
	rm -rf "$stage"
	mkdir -p "$stage/payverge-deploy-$v" "$dest"
	cp -R "$REPO/deploy"/. "$stage/payverge-deploy-$v/"
	rm -f "$stage/payverge-deploy-$v/.env"
	rm -rf "$stage/payverge-deploy-$v/backups"
	COPYFILE_DISABLE=1 tar -czf "$dest/payverge-deploy-$v.tar.gz" -C "$stage" "payverge-deploy-$v"
	if command -v sha256sum >/dev/null 2>&1; then
		hash=$(sha256sum "$dest/payverge-deploy-$v.tar.gz" | awk 'NR==1 { print $1 }')
	else
		hash=$(shasum -a 256 "$dest/payverge-deploy-$v.tar.gz" | awk 'NR==1 { print $1 }')
	fi
	printf '%s  %s\n' "$hash" "payverge-deploy-$v.tar.gz" >"$dest/SHA256SUMS"
	printf '%s\n' '{"mediaType":"application/vnd.dev.sigstore.bundle+json"}' >"$dest/SHA256SUMS.sigstore.json"
}

# install DIR [ARGS...]: run install.sh in DIR with the stubs; output in $out,
# exit status in $status, docker calls in $calls.
install() {
	local dir=$1
	shift
	: >"$WORK/calls"
	status=0
	# STUB_PATH_TAIL replaces the inherited PATH after the stubs (used to hide
	# a real cosign). Unset, this is the same PATH="$STUBS:$PATH" as before.
	out=$(env PATH="$STUBS:${STUB_PATH_TAIL:-$PATH}" STUB_LOG="$WORK/calls" PAYVERGE_READY_TIMEOUT=30 \
		bash "$dir/install.sh" "$@" 2>&1 </dev/null) || status=$?
	calls=$(cat "$WORK/calls")
}

env_value() { sed -n "s/^$1=//p" "$2" | tail -n 1; }

expect_contains() { # expect_contains NAME HAYSTACK NEEDLE
	if [[ $2 == *"$3"* ]]; then pass "$1"; else
		fail "$1: missing '$3'"
		printf '%s\n' "$2" | sed 's/^/    | /' >&2
	fi
}
expect_absent() { # expect_absent NAME HAYSTACK NEEDLE
	if [[ $2 != *"$3"* ]]; then pass "$1"; else fail "$1: unexpected '$3'"; fi
}

FRESH=(--yes --domain pos.example.invalid --admin-email owner@example.com --no-demo)
log_line() { printf '{"level":"%s","msg":"%s","time":"2026-10-03T00:00:00Z"}\n' "$1" "$2"; }

# --- 1. docker compose up fails --------------------------------------------------

dir=$(new_checkout up-fails)
STUB_UP_STATUS=1 install "$dir" "${FRESH[@]}"
[[ $status -ne 0 ]] && pass "up failure: non-zero exit ($status)" || fail "up failure: exit status 0"
expect_contains "up failure: reason" "$out" "docker compose up -d failed (exit 1)"
expect_contains "up failure: compose error shown" "$out" "port is already allocated"
expect_contains "up failure: service state shown" "$out" "payverge-caddy-1 created"
expect_absent "up failure: no success banner" "$out" "Payverge is running"
expect_contains "unresolvable domain: only a warning" "$out" "pos.example.invalid does not resolve yet"
export STUB_UP_STATUS=0

# --- 2. bootstrap outcomes -------------------------------------------------------

# bootstrap NAME LOGLINE: fresh install whose backend logged LOGLINE.
bootstrap() {
	dir=$(new_checkout "$1")
	printf '%s\n' "$(log_line info 'Registration mode: invite')" "$2" >"$WORK/$1.log"
	STUB_BACKEND_LOG="$WORK/$1.log" install "$dir" "${FRESH[@]}"
	env_file=$dir/.env
	generated=$(grep -c '^# ADMIN_PASSWORD was generated' "$env_file" || true)
}

bootstrap created "$(log_line info 'Bootstrap admin o***@example.com created (user id 1)')"
[[ $status -eq 0 ]] && pass "created: exit 0" || fail "created: exit $status"
pw=$(sed -n 's/^  Password     \([A-Za-z0-9-]*\)$/\1/p' <<<"$out")
[[ $pw =~ ^[A-Za-z0-9]{5}(-[A-Za-z0-9]{5}){3}$ ]] && pass "created: password shown" || fail "created: no password in output"
[[ -z $(env_value ADMIN_PASSWORD "$env_file") && $generated == 0 ]] && pass "created: password removed from .env" || fail "created: password still in .env"
expect_contains "created: backend restarted without it" "$calls" "compose up -d backend"
if grep -Eq '^curl .* https://pos\.example\.invalid:443/$' <<<"$calls"; then
	pass "created: frontend probed"
else
	fail "created: frontend not probed"
fi
expect_absent "fresh install: caddy not recreated" "$calls" "force-recreate"
[[ $(env_value PLUGIN_SECRET_KEY "$env_file") =~ ^[0-9a-f]{64}$ ]] && pass "fresh .env: PLUGIN_SECRET_KEY is 64 hex characters" || fail "fresh .env: PLUGIN_SECRET_KEY is not hex"
[[ $(env_value MINIO_ROOT_PASSWORD "$env_file") =~ ^[0-9a-f]{48}$ ]] && pass "fresh .env: MINIO_ROOT_PASSWORD generated" || fail "fresh .env: MINIO_ROOT_PASSWORD missing"
if [[ $(id -u) -ne 0 ]]; then
	[[ $(env_value BACKUP_UID "$env_file") == "$(id -u)" && $(env_value BACKUP_GID "$env_file") == "$(id -g)" ]] &&
		pass "fresh .env: BACKUP_UID/BACKUP_GID are the installer's" || fail "fresh .env: BACKUP_UID/BACKUP_GID missing"
fi

bootstrap took-over "$(log_line warning 'Bootstrap admin o***@example.com matched an existing non-admin account (user id 7); took it over: password set from ADMIN_PASSWORD, 1 other sign-in method(s) unlinked, all sessions signed out, promoted to admin.')"
expect_contains "took over: warned" "$out" "already had a (non-admin) account"
[[ -n $(sed -n 's/^  Password     \([A-Za-z0-9]\{5\}-.*\)$/\1/p' <<<"$out") ]] && pass "took over: password shown" || fail "took over: password not shown"
[[ -z $(env_value ADMIN_PASSWORD "$env_file") ]] && pass "took over: password removed" || fail "took over: password kept"

for refusal in \
	"Bootstrap admin NOT created: ADMIN_PASSWORD rejected: too short. Choose a unique passphrase of at least 12 characters and restart." \
	"Bootstrap admin NOT applied: ADMIN_EMAIL belongs to an existing non-admin account with a linked wallet, which is never promoted automatically. Nothing was changed." \
	"Bootstrap admin NOT applied: another active account holds an email/password login for ADMIN_EMAIL, so an admin with that address could not sign in. Nothing was changed." \
	"Bootstrap admin for o***@example.com failed: connection reset"; do
	name="refused ($(cut -c1-28 <<<"$refusal"))"
	bootstrap refused "$(log_line error "$refusal")"
	[[ $status -eq 0 ]] && pass "$name: exit 0" || fail "$name: exit $status"
	expect_contains "$name: warned with the backend's reason" "$out" "${refusal:0:40}"
	expect_contains "$name: summary says not set" "$out" "Password     not set"
	[[ -n $(env_value ADMIN_PASSWORD "$env_file") && $generated == 1 ]] && pass "$name: password kept for the retry" || fail "$name: password lost"
	expect_absent "$name: backend not restarted" "$calls" "compose up -d backend"
	rm -rf "$WORK/refused"
done

bootstrap ignored "$(log_line info 'ADMIN_PASSWORD ignored: o***@example.com already exists and its password is never overwritten at boot.')"
expect_contains "ignored: warned" "$out" "its password was NOT changed"
# The password was never shown, and may be the one an unfinished run used.
pw=$(sed -n 's/^  Password     \([A-Za-z0-9-]*\)$/\1/p' <<<"$out")
[[ $pw =~ ^[A-Za-z0-9]{5}(-[A-Za-z0-9]{5}){3}$ ]] && pass "ignored: unseen password shown" || fail "ignored: unseen password discarded"
expect_contains "ignored: says when it works" "$out" "works only if that run created the account"
expect_contains "ignored: points at the reset" "$out" 'README.md ("Admin access")'
[[ -z $(env_value ADMIN_PASSWORD "$env_file") ]] && pass "ignored: password removed" || fail "ignored: password kept"

bootstrap silent "$(log_line info 'Server listening on :8080')"
expect_contains "no outcome: warned" "$out" "does not say whether it created the admin account"
[[ -n $(env_value ADMIN_PASSWORD "$env_file") ]] && pass "no outcome: password kept" || fail "no outcome: password lost"
expect_absent "no outcome: password not shown as set" "$out" "It is shown only"

# A refusal followed by a later success (restart after a fix) counts as success.
bootstrap retried "$(log_line error 'Bootstrap admin NOT created: ADMIN_PASSWORD rejected: too short.')
$(log_line info 'Bootstrap admin o***@example.com created (user id 2)')"
[[ -z $(env_value ADMIN_PASSWORD "$env_file") ]] && pass "newest outcome wins" || fail "newest outcome ignored"

# --- 3. upgrades take a backup first --------------------------------------------

# upgrade_checkout NAME: an existing install pinned to 1.0.0 without BACKUP_UID.
upgrade_checkout() {
	dir=$(new_checkout "$1")
	STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --version 1.0.0 >/dev/null
	sed -i.bak '/^BACKUP_UID=/d;/^BACKUP_GID=/d' "$dir/.env" && rm -f "$dir/.env.bak"
}

upgrade_checkout upgrade
STUB_DB_VOLUME=1 install "$dir" --yes --version 1.1.0
[[ $status -eq 0 ]] && pass "upgrade: exit 0" || fail "upgrade: exit $status"
expect_contains "upgrade: backup taken" "$calls" "compose run --rm -T backup once"
expect_contains "upgrade: backup stamped with the installed version" "$calls" "backup-version=1.0.0"
first_backup=$(grep -n 'backup once' <<<"$calls" | head -n 1 | cut -d: -f1)
first_up=$(grep -n '^compose up' <<<"$calls" | head -n 1 | cut -d: -f1)
((first_backup < first_up)) && pass "upgrade: backup before up" || fail "upgrade: backup after up"
[[ $(env_value PAYVERGE_VERSION "$dir/.env") == 1.1.0 ]] && pass "upgrade: version set" || fail "upgrade: version not set"
if [[ $(id -u) -ne 0 ]]; then
	[[ $(env_value BACKUP_UID "$dir/.env") == "$(id -u)" ]] && pass "upgrade: BACKUP_UID added to an old .env" || fail "upgrade: BACKUP_UID not added"
fi
expect_contains "upgrade: rollback names the pre-upgrade set" "$out" "pre-upgrade backup set: daily/20261003T091500Z (version 1.0.0)"
expect_contains "upgrade: rollback restores that exact set" "$out" "docker compose --profile restore run --rm restore daily/20261003T091500Z --yes"
expect_contains "upgrade: rollback pins the previous version" "$out" "set PAYVERGE_VERSION=1.0.0 in .env"
expect_absent "upgrade: no 'newest set' advice" "$out" "restore the newest set"
expect_contains "upgrade: caddy recreated for the new Caddyfile" "$calls" "compose up -d --force-recreate --no-deps caddy"
recreate=$(grep -n 'force-recreate --no-deps caddy' <<<"$calls" | head -n 1 | cut -d: -f1 || true)
((${recreate:-0} > first_up)) && pass "upgrade: caddy recreated after up -d" || fail "upgrade: caddy recreated before up -d"

upgrade_checkout unnamed-set
STUB_DB_VOLUME=1 STUB_BACKUP_LOG=quiet install "$dir" --yes --version 1.1.0
[[ $status -eq 0 ]] && pass "unnamed set: exit 0" || fail "unnamed set: exit $status"
expect_contains "unnamed set: warns to pick the pre-upgrade set" "$out" "could not read the name of the pre-upgrade backup set"
expect_absent "unnamed set: no restore command with a guessed name" "$out" "run --rm restore daily/"

upgrade_checkout caddy-fails
STUB_DB_VOLUME=1 STUB_CADDY_STATUS=1 install "$dir" --yes --version 1.1.0
[[ $status -ne 0 ]] && pass "caddy recreate failure: non-zero exit" || fail "caddy recreate failure: exit 0"
expect_contains "caddy recreate failure: explained" "$out" "recreating caddy with the new Caddyfile failed (exit 1)"

upgrade_checkout backup-fails
STUB_DB_VOLUME=1 STUB_BACKUP_STATUS=1 install "$dir" --yes --version 1.1.0
[[ $status -ne 0 ]] && pass "failed backup: non-zero exit" || fail "failed backup: exit 0"
expect_contains "failed backup: explained" "$out" "the backup before the upgrade failed, so nothing was changed"
[[ $(env_value PAYVERGE_VERSION "$dir/.env") == 1.0.0 ]] && pass "failed backup: version unchanged" || fail "failed backup: version changed"
expect_absent "failed backup: nothing started" "$calls" "compose up"
expect_absent "failed backup: no ERR-trap noise" "$out" "install.sh stopped at line"

upgrade_checkout no-backup
STUB_DB_VOLUME=1 install "$dir" --yes --version 1.1.0 --no-backup
expect_absent "--no-backup: no backup" "$calls" "backup once"
expect_contains "--no-backup: warned" "$out" "upgrading without a backup set first"

upgrade_checkout same-version
STUB_DB_VOLUME=1 install "$dir" --yes
expect_absent "re-run at the same version: no backup" "$calls" "backup once"

upgrade_checkout fresh-volume
STUB_DB_VOLUME=0 install "$dir" --yes --version 1.1.0
expect_absent "no database yet: no backup" "$calls" "backup once"

# PostgreSQL 15 data in the db volume and none in pgdata: the release files
# are in place, but nothing starts and upgrade-postgres.sh is named.
upgrade_checkout pg15-volume
STUB_DB_VOLUME=1 STUB_PG15=1 install "$dir" --yes --version 1.1.0
[[ $status -ne 0 ]] && pass "PostgreSQL 15 volume: non-zero exit" || fail "PostgreSQL 15 volume: exit 0"
expect_contains "PostgreSQL 15 volume: asks for the guard's check" "$calls" "pg18-guard.sh check"
expect_contains "PostgreSQL 15 volume: points at upgrade-postgres.sh" "$out" "./upgrade-postgres.sh"
expect_contains "PostgreSQL 15 volume: points at the docs" "$out" "docs/self-hosting/postgresql-15.md"
expect_absent "PostgreSQL 15 volume: nothing started" "$calls" "compose up"
expect_absent "PostgreSQL 15 volume: no ERR-trap noise" "$out" "install.sh stopped at line"
expect_contains "PostgreSQL 15 volume: backup still taken first" "$calls" "compose run --rm -T backup once"

# PostgreSQL 15 ran on db after the upgrade (a rollback): pgdata is stale.
upgrade_checkout stale-pgdata
STUB_DB_VOLUME=1 STUB_GUARD_STATUS=4 install "$dir" --yes --version 1.1.0
[[ $status -ne 0 ]] && pass "stale pgdata: non-zero exit" || fail "stale pgdata: exit 0"
expect_contains "stale pgdata: names the stale volume" "$out" "_pgdata"
expect_contains "stale pgdata: says a rollback happened" "$out" "rollback"
expect_absent "stale pgdata: nothing started" "$calls" "compose up"

# The guard check itself failing (no image, broken daemon) is not "no upgrade".
upgrade_checkout guard-error
STUB_DB_VOLUME=1 STUB_GUARD_STATUS=125 install "$dir" --yes --version 1.1.0
[[ $status -ne 0 ]] && pass "guard check error: non-zero exit" || fail "guard check error: exit 0"
expect_contains "guard check error: says the check failed" "$out" "could not check which PostgreSQL version"
expect_contains "guard check error: shows the error" "$out" "stub guard: status 125"
expect_absent "guard check error: nothing started" "$calls" "compose up"

upgrade_checkout pg18-volume
STUB_DB_VOLUME=1 STUB_PG15=0 install "$dir" --yes --version 1.1.0
[[ $status -eq 0 ]] && pass "PostgreSQL 18 data in place: upgrade proceeds" || fail "PostgreSQL 18 data in place: exit $status"

# Files from before PostgreSQL 18 (no pg18-guard.sh): the db volume is never
# changed by the upgrade, so the hint is the old files, not a restore that
# would run an old backend on PostgreSQL 18.
upgrade_checkout pre-pg18-files
sed -i.bak 's/pg18-guard\.sh/pg-entrypoint.sh/g' "$dir/docker-compose.yml" && rm -f "$dir/docker-compose.yml.bak"
STUB_DB_VOLUME=1 install "$dir" --yes --version 1.1.0
expect_contains "pre-PostgreSQL-18 files: backup still taken" "$calls" "compose run --rm -T backup once"
expect_contains "pre-PostgreSQL-18 files: names the set" "$out" "pre-upgrade backup set: daily/20261003T091500Z (version 1.0.0)"
expect_contains "pre-PostgreSQL-18 files: rollback puts the old files back" "$out" "put back the deploy files you upgraded from, with PAYVERGE_VERSION=1.0.0 in .env"
expect_contains "pre-PostgreSQL-18 files: points at the docs" "$out" "docs/self-hosting/postgresql-15.md"
expect_absent "pre-PostgreSQL-18 files: no restore recipe" "$out" "docker compose --profile restore run --rm restore daily/"
expect_contains "pre-PostgreSQL-18 files: warns when the images cannot be kept" "$out" "could not keep this install's images"

# The same, with the old images cached: they are kept under VERSION-pg15
# before the pull can replace a reused tag, and the rollback names that tag.
upgrade_checkout pre-pg18-images
sed -i.bak 's/pg18-guard\.sh/pg-entrypoint.sh/g' "$dir/docker-compose.yml" && rm -f "$dir/docker-compose.yml.bak"
STUB_DB_VOLUME=1 STUB_OLD_IMAGES=1 install "$dir" --yes --version 1.1.0
expect_contains "pre-PostgreSQL-18 images: backend kept" "$calls" "image tag ghcr.io/stdevmac/payverge-backend:1.0.0 ghcr.io/stdevmac/payverge-backend:1.0.0-pg15"
expect_contains "pre-PostgreSQL-18 images: frontend kept" "$calls" "image tag ghcr.io/stdevmac/payverge-frontend:1.0.0 ghcr.io/stdevmac/payverge-frontend:1.0.0-pg15"
expect_contains "pre-PostgreSQL-18 images: rollback uses the kept tag" "$out" "with PAYVERGE_VERSION=1.0.0-pg15 in .env"
expect_absent "pre-PostgreSQL-18 images: no warning" "$out" "could not keep this install's images"

# A pre-release install pinned to the very version being installed (1.0.0 ->
# 1.0.0): the tag does not change, but the files and images do, so it still
# takes the backup and keeps the images.
upgrade_checkout pre-pg18-same-tag
sed -i.bak 's/pg18-guard\.sh/pg-entrypoint.sh/g' "$dir/docker-compose.yml" && rm -f "$dir/docker-compose.yml.bak"
STUB_DB_VOLUME=1 STUB_OLD_IMAGES=1 install "$dir" --yes --version 1.0.0
expect_contains "pre-PostgreSQL-18 same tag: backup taken" "$calls" "compose run --rm -T backup once"
expect_contains "pre-PostgreSQL-18 same tag: says why" "$out" "files from before PostgreSQL 18 -> 1.0.0"
expect_contains "pre-PostgreSQL-18 same tag: images kept" "$calls" "image tag ghcr.io/stdevmac/payverge-backend:1.0.0 ghcr.io/stdevmac/payverge-backend:1.0.0-pg15"

# --no-backup skips the backup set, not the image keep: the pull would still
# replace the pre-release images, so they are tagged and the rollback named.
upgrade_checkout pre-pg18-no-backup
sed -i.bak 's/pg18-guard\.sh/pg-entrypoint.sh/g' "$dir/docker-compose.yml" && rm -f "$dir/docker-compose.yml.bak"
STUB_DB_VOLUME=1 STUB_OLD_IMAGES=1 install "$dir" --yes --version 1.0.0 --no-backup
expect_absent "pre-PostgreSQL-18 --no-backup: no backup" "$calls" "backup once"
expect_contains "pre-PostgreSQL-18 --no-backup: backend kept" "$calls" "image tag ghcr.io/stdevmac/payverge-backend:1.0.0 ghcr.io/stdevmac/payverge-backend:1.0.0-pg15"
expect_contains "pre-PostgreSQL-18 --no-backup: frontend kept" "$calls" "image tag ghcr.io/stdevmac/payverge-frontend:1.0.0 ghcr.io/stdevmac/payverge-frontend:1.0.0-pg15"
expect_contains "pre-PostgreSQL-18 --no-backup: rollback uses the kept tag" "$out" "with PAYVERGE_VERSION=1.0.0-pg15 in .env"
expect_absent "pre-PostgreSQL-18 --no-backup: no backup set named" "$out" "restore daily/"
tag_line=$(grep -n 'image tag ghcr.io/stdevmac/payverge-backend' <<<"$calls" | head -n 1 | cut -d: -f1)
pull_line=$(grep -n '^compose pull' <<<"$calls" | head -n 1 | cut -d: -f1 || true)
((tag_line < ${pull_line:-999999})) && pass "pre-PostgreSQL-18 --no-backup: kept before the pull" || fail "pre-PostgreSQL-18 --no-backup: pull before the keep"

# The backup ran but its set name could not be read: the images are still kept.
upgrade_checkout pre-pg18-unnamed-set
sed -i.bak 's/pg18-guard\.sh/pg-entrypoint.sh/g' "$dir/docker-compose.yml" && rm -f "$dir/docker-compose.yml.bak"
STUB_DB_VOLUME=1 STUB_OLD_IMAGES=1 STUB_BACKUP_LOG=quiet install "$dir" --yes --version 1.0.0
expect_contains "pre-PostgreSQL-18 unnamed set: images kept" "$calls" "image tag ghcr.io/stdevmac/payverge-backend:1.0.0 ghcr.io/stdevmac/payverge-backend:1.0.0-pg15"
expect_contains "pre-PostgreSQL-18 unnamed set: rollback uses the kept tag" "$out" "with PAYVERGE_VERSION=1.0.0-pg15 in .env"

# --- 3b. downgrades -------------------------------------------------------------

upgrade_checkout downgrade
STUB_DB_VOLUME=1 install "$dir" --yes --version 1.1.0
cp "$dir/.env" "$WORK/downgrade.env"
for older in 1.0.3 v1.0.3 1.1.0-rc.1; do
	STUB_DB_VOLUME=1 install "$dir" --yes --version "$older"
	[[ $status -ne 0 ]] && pass "downgrade to $older: refused" || fail "downgrade to $older: exit 0"
	expect_contains "downgrade to $older: points at the rollback" "$out" 'README.md ("Upgrades")'
	expect_contains "downgrade to $older: names the flag" "$out" "--allow-downgrade"
	cmp -s "$dir/.env" "$WORK/downgrade.env" && pass "downgrade to $older: .env unchanged" || fail "downgrade to $older: .env changed"
	expect_absent "downgrade to $older: no backup" "$calls" "backup once"
	expect_absent "downgrade to $older: nothing started" "$calls" "compose up"
done
STUB_DB_VOLUME=1 install "$dir" --yes --version 1.0.3 --allow-downgrade
[[ $status -eq 0 && $(env_value PAYVERGE_VERSION "$dir/.env") == 1.0.3 ]] && pass "--allow-downgrade: goes back" || fail "--allow-downgrade: exit $status"
expect_contains "--allow-downgrade: warned" "$out" "going back from 1.1.0 to 1.0.3"
expect_contains "--allow-downgrade: backup taken" "$calls" "compose run --rm -T backup once"
STUB_DB_VOLUME=1 PAYVERGE_ALLOW_DOWNGRADE=1 install "$dir" --yes --version 1.0.2
[[ $status -eq 0 ]] && pass "PAYVERGE_ALLOW_DOWNGRADE=1: goes back" || fail "PAYVERGE_ALLOW_DOWNGRADE=1: exit $status"
# The documented rollback sets the version back by hand; the installer then
# brings back the files of that release without the flag.
cp "$WORK/downgrade.env" "$dir/.env"
sed -i.bak 's/^PAYVERGE_VERSION=.*/PAYVERGE_VERSION=1.0.3/' "$dir/.env"
STUB_DB_VOLUME=1 install "$dir" --yes --version 1.0.3
[[ $status -eq 0 ]] && pass "documented rollback: no flag needed" || fail "documented rollback: exit $status"
# A database that a newer release has migrated: refused with every flag, while
# the app still runs, and also when only .env was set back.
upgrade_checkout downgrade-schema
STUB_DB_VOLUME=1 install "$dir" --yes --version 1.3.1
set_version() { sed -i.bak "s/^PAYVERGE_VERSION=.*/PAYVERGE_VERSION=$1/" "$dir/.env" && rm -f "$dir/.env.bak"; }
# INSTALLED DATABASE TARGET KNOWN: TARGET knows migrations up to KNOWN.
for row in "1.4.0 3 1.3.1 2" "1.4.0 3 1.2.0 2" "1.3.1 2 1.1.0 1" "1.3.1 2 v1.0.3 0" "1.3.1 3 1.3.1 2"; do
	read -r installed schema older known <<<"$row"
	set_version "$installed"
	cp "$dir/.env" "$WORK/downgrade-schema.env"
	what="database $schema, $installed to $older"
	STUB_DB_VOLUME=1 STUB_SCHEMA=$schema install "$dir" --yes --version "$older" --allow-downgrade
	[[ $status -ne 0 ]] && pass "$what: refused" || fail "$what: exit 0"
	expect_contains "$what: says why" "$out" "${older#v} cannot run on this database"
	expect_contains "$what: names both versions" "$out" "the database is at version $schema, and ${older#v} knows versions up to $known"
	expect_contains "$what: shows the restore" "$out" "docker compose --profile restore run --rm restore daily/SET --yes"
	cmp -s "$dir/.env" "$WORK/downgrade-schema.env" && pass "$what: .env unchanged" || fail "$what: .env changed"
	for call in "backup once" "compose stop" "compose pull" "compose up"; do
		expect_absent "$what: no $call" "$calls" "$call"
	done
done
# INSTALLED DATABASE TARGET: the target knows the database, or cannot be judged.
for row in "1.3.1 2 1.2.0" "1.5.0 3 1.4.0" "1.3.1 2 1.3.1" "1.3.1 2 1.4.0"; do
	read -r installed schema target <<<"$row"
	set_version "$installed"
	STUB_DB_VOLUME=1 STUB_SCHEMA=$schema install "$dir" --yes --version "$target" --allow-downgrade
	[[ $status -eq 0 && $(env_value PAYVERGE_VERSION "$dir/.env") == "$target" ]] &&
		pass "database $schema, $installed to $target: goes on" || fail "database $schema, $installed to $target: exit $status"
done
# The list in install.sh must know every migration but the newest, which only the
# release that is being made has. A new migration needs a line for the releases
# before it.
newest=$(find "$REPO/backend/migrations" -name '*.up.sql' | sed 's|.*/0*\([0-9]*\)_.*|\1|' | sort -n | tail -n 1)
listed=$(sed -n '/^schema_of_release()/,/^}/s/^[[:space:]]*echo \([0-9]*\)$/\1/p' "$REPO/deploy/install.sh" | sort -n | tail -n 1)
[[ -n $listed && $listed -ge $((newest - 1)) ]] && pass "schema_of_release: lists the releases before migration $newest" ||
	fail "schema_of_release in deploy/install.sh ends at migration $listed, and backend/migrations at $newest: add the releases that end at $((newest - 1))"

# 1.10.0 is newer than 1.9.0, and a release is newer than its pre-release.
for pair in "1.9.0 1.10.0" "1.10.0-rc.1 1.10.0" "1.0.0-pg15 1.0.0" \
	"1.1.0-rc.1 1.1.0-rc.2" "1.1.0-rc.9 1.1.0-rc.10" "1.1.0-beta.2 1.1.0-rc.1" "1.1.0-rc 1.1.0-rc.1" \
	"1.1.0-rc.2 1.1.0-rc.2" "1.1.0-rc.2-pg15 1.1.0-rc.2" "1.0.0-pg15 1.0.0-pg15"; do
	sed -i.bak "s/^PAYVERGE_VERSION=.*/PAYVERGE_VERSION=${pair% *}/" "$dir/.env"
	STUB_DB_VOLUME=1 install "$dir" --yes --version "${pair#* }"
	[[ $status -eq 0 ]] && pass "upgrade ${pair/ / to }: accepted" || fail "upgrade ${pair/ / to }: exit $status"
done
# Among pre-releases of one version the suffixes decide.
for pair in "1.1.0-rc.2 1.1.0-rc.1" "1.1.0-rc.10 1.1.0-rc.9" "1.1.0-rc.1 1.1.0-beta.2" "1.1.0-rc.1 1.1.0-rc" "1.1.0-rc.1 1.1.0-1"; do
	sed -i.bak "s/^PAYVERGE_VERSION=.*/PAYVERGE_VERSION=${pair% *}/" "$dir/.env"
	STUB_DB_VOLUME=1 install "$dir" --yes --version "${pair#* }"
	[[ $status -ne 0 ]] && pass "downgrade ${pair/ / to }: refused" || fail "downgrade ${pair/ / to }: accepted"
	expect_contains "downgrade ${pair/ / to }: names the flag" "$out" "--allow-downgrade"
done

# --- 3c. .env as compose reads it -----------------------------------------------

# set_line KEY VALUE: replace (or append) a line of $dir/.env as typed.
set_line() {
	sed -i.bak "/^$1=/d" "$dir/.env" && rm -f "$dir/.env.bak"
	printf '%s=%s\n' "$1" "$2" >>"$dir/.env"
}

upgrade_checkout env-comments
STUB_DB_VOLUME=1 install "$dir" --yes # adds BACKUP_UID, so nothing is left to change
set_line PAYVERGE_VERSION '1.0.0 # pinned'
set_line TRUSTED_PROXY_CIDRS '10.0.0.0/24 # the lan'
set_line PUBLIC_URL 'https://pos.example.invalid/  '
cp "$dir/.env" "$WORK/env-comments.env"
STUB_DB_VOLUME=1 install "$dir" --yes
[[ $status -eq 0 ]] && pass "comments in .env: exit 0" || { fail "comments in .env: exit $status"; printf '%s\n' "$out" >&2; }
cmp -s "$dir/.env" "$WORK/env-comments.env" && pass "comments in .env: file left as it was" || fail "comments in .env: file changed"
expect_absent "comments in .env: same version, no backup" "$calls" "backup once"
expect_contains "PUBLIC_URL with a slash: one slash in the summary" "$out" "Sign in      https://pos.example.invalid/dashboard"

for bad in 'TLS_TERMINATION=proxy # nginx in front' 'TLS_TERMINATION="proxy" # nginx' 'TRUSTED_PROXY_CIDRS=10.0.0.0/8,172.16.0.0/12' 'DOMAIN=https://pos.example.invalid' 'DOMAIN='; do
	upgrade_checkout "refused-$((${refused_n:-0} + 1))" && refused_n=$((${refused_n:-0} + 1))
	set_line "${bad%%=*}" "${bad#*=}"
	cp "$dir/.env" "$WORK/refused.env"
	STUB_DB_VOLUME=1 install "$dir" --yes --version 1.1.0
	[[ $status -ne 0 ]] && pass "$bad: refused" || fail "$bad: accepted"
	expect_contains "$bad: names the key" "$out" "${bad%%=*}"
	cmp -s "$dir/.env" "$WORK/refused.env" && pass "$bad: .env unchanged" || fail "$bad: .env changed"
	expect_absent "$bad: refused before the backup" "$calls" "backup once"
	expect_absent "$bad: nothing started" "$calls" "compose up"
done

upgrade_checkout https-port-only
set_line HTTPS_PORT 8443
STUB_DB_VOLUME=1 install "$dir" --yes
expect_contains "HTTPS_PORT without PUBLIC_URL: warned" "$out" "set PUBLIC_URL=https://pos.example.invalid:8443"
set_line PUBLIC_URL https://pos.example.invalid:8443
STUB_DB_VOLUME=1 install "$dir" --yes
expect_absent "HTTPS_PORT with PUBLIC_URL: no warning" "$out" "PUBLIC_URL is not set"

# A Windows editor saved .env after a --no-start run: the generated password
# is still shown once and taken out.
dir=$(new_checkout crlf)
install "$dir" "${FRESH[@]}" --no-start
pending=$(env_value ADMIN_PASSWORD "$dir/.env")
sed $'s/$/\r/' "$dir/.env" >"$dir/.env.crlf" && mv "$dir/.env.crlf" "$dir/.env"
printf '%s\n' "$(log_line info 'Bootstrap admin o***@example.com created (user id 1)')" >"$WORK/crlf.log"
STUB_BACKEND_LOG="$WORK/crlf.log" install "$dir" --yes
expect_contains "Windows line ends: generated password shown" "$out" "  Password     $pending"
! grep -qF -- "$pending" "$dir/.env" && pass "Windows line ends: password removed" || fail "Windows line ends: password still in .env"
! grep -q 'was generated by install.sh' "$dir/.env" && pass "Windows line ends: mark removed" || fail "Windows line ends: mark left"

# --- 3d. a symlinked .env ---------------------------------------------------------

upgrade_checkout linked-env
mkdir "$WORK/etc"
mv "$dir/.env" "$WORK/etc/payverge.env"
ln -s ../../etc/payverge.env "$dir/.env"
STUB_DB_VOLUME=1 install "$dir" --yes --version 1.1.0
[[ $status -eq 0 ]] && pass "linked .env: exit 0" || { fail "linked .env: exit $status"; printf '%s\n' "$out" >&2; }
[[ -L $dir/.env ]] && pass "linked .env: still a link" || fail "linked .env: replaced by a file"
[[ $(env_value PAYVERGE_VERSION "$WORK/etc/payverge.env") == 1.1.0 ]] && pass "linked .env: target has the new version" || fail "linked .env: target not updated"
STUB_DB_VOLUME=1 STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --force
[[ -L $dir/.env && $status -eq 0 ]] && pass "linked .env, --force: still a link" || fail "linked .env, --force: exit $status or link replaced"
[[ -n $(find "$dir" -maxdepth 1 -name '.env.bak-*') ]] && pass "linked .env, --force: copy kept next to the link" || fail "linked .env, --force: no copy"

# --- 4. TLS_TERMINATION=proxy ---------------------------------------------------

dir=$(new_checkout default-edge)
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}"
expect_contains "default edge: HTTPS probed" "$calls" "https://pos.example.invalid:443/api/v1/health/live"
expect_absent "default edge: no proxy note" "$out" "TLS_TERMINATION=proxy"

printf 'TLS_TERMINATION=proxy\nHTTP_PORT=127.0.0.1:8080\nHTTPS_PORT=127.0.0.1:8443\n' >>"$dir/.env"
STUB_DB_VOLUME=1 install "$dir" --yes
[[ $status -eq 0 ]] && pass "proxy: exit 0" || fail "proxy: exit $status"
expect_contains "proxy: Caddy probed over HTTP on the bound port" "$calls" "--resolve pos.example.invalid:8080:127.0.0.1 http://pos.example.invalid:8080/api/v1/health/live"
expect_absent "proxy: no HTTPS probe" "$calls" "https://"
expect_contains "proxy: says where to forward" "$out" "forwards it to http://127.0.0.1:8080"
expect_contains "proxy: next step names the address" "$out" "must forward https://pos.example.invalid to http://127.0.0.1:8080"
expect_absent "proxy: no certificate hint" "$out" "a public certificate needs ports 80 and 443"
expect_absent "proxy: no DNS hint" "$out" "does not resolve yet"
expect_contains "proxy: URL stays https://DOMAIN" "$out" "URL          https://pos.example.invalid"
expect_contains "proxy: says where to sign in" "$out" "Sign in      https://pos.example.invalid/dashboard"

# A front proxy with Caddy's ports left on every interface would let clients
# skip the proxy (and its TLS) entirely, so the installer refuses it.
for ports in 'HTTP_PORT=80' 'HTTP_PORT=8080' '' 'HTTP_PORT=127.0.0.1:8080\nHTTPS_PORT=8443'; do
	sed -i.bak -e '/^HTTP_PORT=/d' -e '/^HTTPS_PORT=/d' "$dir/.env"
	[[ -z $ports ]] || printf '%b\n' "$ports" >>"$dir/.env"
	STUB_DB_VOLUME=1 install "$dir" --yes
	label=${ports//\\n/ }
	[[ $status -ne 0 ]] && pass "proxy: refuses unbound ports (${label:-defaults})" || fail "proxy: accepted unbound ports (${label:-defaults})"
	expect_contains "proxy: unbound ports (${label:-defaults}) names the fix" "$out" "HTTP_PORT=127.0.0.1:8080"
	expect_absent "proxy: unbound ports (${label:-defaults}) starts nothing" "$calls" "compose up"
done
sed -i.bak -e '/^HTTP_PORT=/d' -e '/^HTTPS_PORT=/d' "$dir/.env"
printf 'HTTP_PORT=0.0.0.0:8080\nHTTPS_PORT=0.0.0.0:8443\n' >>"$dir/.env"
STUB_DB_VOLUME=1 install "$dir" --yes
[[ $status -eq 0 ]] && pass "proxy: an explicit 0.0.0.0 bind is accepted" || { fail "proxy: explicit 0.0.0.0 bind refused"; printf '%s\n' "$out" >&2; }

# --- 4b. TRUSTED_PROXY_CIDRS validation -----------------------------------------

dir=$(new_checkout proxy-cidrs)
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}"
for bad in '10.0.0.0/8,172.16.0.0/12' '0.0.0.0/0' '::/0' '0.0.0.0/1 128.0.0.0/1' '::/1 8000::/1' '10.0.0.0/7' 'fc00::/15' '10.0.0.0/33' '300.1.1.1' 'example.com' '10.0.0.0/8 }' ''; do
	sed -i.bak '/^TRUSTED_PROXY_CIDRS=/d' "$dir/.env"
	printf 'TRUSTED_PROXY_CIDRS="%s"\n' "$bad" >>"$dir/.env"
	STUB_DB_VOLUME=1 STUB_BACKEND_LOG=/dev/null install "$dir" --yes
	if [[ -z $bad ]]; then
		[[ $status -eq 0 ]] && pass "proxy cidrs: empty is accepted" || fail "proxy cidrs: empty refused"
	else
		[[ $status -ne 0 ]] && pass "proxy cidrs: refuses '$bad'" || fail "proxy cidrs: accepted '$bad'"
		expect_contains "proxy cidrs: '$bad' names the format" "$out" "space-separated IPv4/IPv6"
	fi
done
sed -i.bak '/^TRUSTED_PROXY_CIDRS=/d' "$dir/.env"
printf 'TRUSTED_PROXY_CIDRS="10.0.0.0/24 172.18.0.1 fd00::/64 private_ranges"\n' >>"$dir/.env"
STUB_DB_VOLUME=1 STUB_BACKEND_LOG=/dev/null install "$dir" --yes
[[ $status -eq 0 ]] && pass "proxy cidrs: valid list accepted" || { fail "proxy cidrs: valid list refused"; printf '%s\n' "$out" >&2; }

# --- 4c. dry run --------------------------------------------------------------------

dir=$(new_checkout dry-no-email)
install "$dir" --yes --dry-run --domain localhost
[[ $status -ne 0 ]] && pass "dry run without admin email: non-zero exit ($status)" || fail "dry run without admin email: exit 0"
expect_contains "dry run without admin email: says why" "$out" "no admin email"
[[ ! -e $dir/.env ]] && pass "dry run: no .env written" || fail "dry run: .env written"

dir=$(new_checkout dry-hung-docker)
started=$SECONDS
STUB_DOCKER_HANG=1 PAYVERGE_DOCKER_TIMEOUT=2 install "$dir" --yes --dry-run --domain localhost --admin-email owner@example.com
elapsed=$((SECONDS - started))
[[ $status -eq 0 ]] && pass "dry run, hung daemon: exit 0" || { fail "dry run, hung daemon: exit $status"; printf '%s\n' "$out" >&2; }
((elapsed < 30)) && pass "dry run, hung daemon: gave up after the timeout (${elapsed}s)" || fail "dry run, hung daemon: blocked ${elapsed}s"
expect_contains "dry run, hung daemon: warned" "$out" "cannot talk to the Docker daemon"
expect_contains "dry run, hung daemon: finished" "$out" "Dry run complete"

# --- 4d. ports and project name ------------------------------------------------------

dir=$(new_checkout trial-loopback)
STUB_BACKEND_LOG=/dev/null install "$dir" --yes --domain localhost --admin-email owner@example.com --no-demo
[[ $status -eq 0 ]] && pass "trial: installs" || { fail "trial: exit $status"; printf '%s\n' "$out" >&2; }
[[ $(env_value HTTP_PORT "$dir/.env") == 127.0.0.1:80 ]] && pass "trial: HTTP on loopback" || fail "trial: HTTP_PORT=$(env_value HTTP_PORT "$dir/.env")"
[[ $(env_value HTTPS_PORT "$dir/.env") == 127.0.0.1:443 ]] && pass "trial: HTTPS on loopback" || fail "trial: HTTPS_PORT=$(env_value HTTPS_PORT "$dir/.env")"
[[ $(env_value HSTS_POLICY "$dir/.env") == max-age=0 ]] && pass "trial: HSTS withdrawn" || fail "trial: HSTS_POLICY=$(env_value HSTS_POLICY "$dir/.env")"
[[ -z $(env_value PUBLIC_URL "$dir/.env") ]] && pass "trial: default port needs no PUBLIC_URL" || fail "trial: PUBLIC_URL set"

dir=$(new_checkout trial-ports)
STUB_BACKEND_LOG=/dev/null install "$dir" --yes --domain localhost --admin-email owner@example.com --no-demo --http-port 8080 --https-port 0.0.0.0:8443
[[ $(env_value HTTP_PORT "$dir/.env") == 127.0.0.1:8080 ]] && pass "trial ports: bare port bound to loopback" || fail "trial ports: HTTP_PORT=$(env_value HTTP_PORT "$dir/.env")"
[[ $(env_value HTTPS_PORT "$dir/.env") == 0.0.0.0:8443 ]] && pass "trial ports: explicit bind kept" || fail "trial ports: HTTPS_PORT=$(env_value HTTPS_PORT "$dir/.env")"
[[ $(env_value PUBLIC_URL "$dir/.env") == https://localhost:8443 ]] && pass "trial ports: PUBLIC_URL uses the port only" || fail "trial ports: PUBLIC_URL=$(env_value PUBLIC_URL "$dir/.env")"

dir=$(new_checkout demo-home)
STUB_BACKEND_LOG=/dev/null install "$dir" --yes --domain localhost --admin-email owner@example.com --demo
[[ $status -eq 0 ]] && pass "demo: installs" || { fail "demo: exit $status"; printf '%s\n' "$out" >&2; }
[[ $(env_value DEMO_DATA "$dir/.env") == true ]] && pass "demo: DEMO_DATA set" || fail "demo: DEMO_DATA=$(env_value DEMO_DATA "$dir/.env")"
[[ $(env_value PRIMARY_VENUE "$dir/.env") == bodegon-mesa-larga ]] && pass "demo: storefront served at /" || fail "demo: PRIMARY_VENUE=$(env_value PRIMARY_VENUE "$dir/.env")"
dir=$(new_checkout no-demo-home)
STUB_BACKEND_LOG=/dev/null install "$dir" --yes --domain localhost --admin-email owner@example.com --no-demo
[[ -z $(env_value PRIMARY_VENUE "$dir/.env") ]] && pass "no demo: PRIMARY_VENUE left unset" || fail "no demo: PRIMARY_VENUE=$(env_value PRIMARY_VENUE "$dir/.env")"

dir=$(new_checkout public-bind)
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --http-port 127.0.0.1:8080 --https-port '[::1]:8443'
[[ $status -eq 0 ]] && pass "ADDR:PORT accepted" || { fail "ADDR:PORT refused"; printf '%s\n' "$out" >&2; }
[[ $(env_value HTTPS_PORT "$dir/.env") == '[::1]:8443' ]] && pass "ADDR:PORT: IPv6 bind written" || fail "ADDR:PORT: HTTPS_PORT=$(env_value HTTPS_PORT "$dir/.env")"
dir=$(new_checkout public-default)
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}"
[[ -z $(env_value HTTP_PORT "$dir/.env")$(env_value HTTPS_PORT "$dir/.env") ]] && pass "public domain: ports left at the compose default" || fail "public domain: bind written"
[[ -z $(env_value HSTS_POLICY "$dir/.env") ]] && pass "public domain: HSTS left at the compose default" || fail "public domain: HSTS_POLICY=$(env_value HSTS_POLICY "$dir/.env")"
for bad in 'abc' '0' '70000' 'localhost:8080' '1.2.3.4:' ':8080'; do
	dir=$(new_checkout "bad-port-${bad//[^a-z0-9]/_}")
	install "$dir" "${FRESH[@]}" --https-port "$bad"
	[[ $status -ne 0 ]] && pass "refuses --https-port '$bad'" || fail "accepted --https-port '$bad'"
done

dir=$(new_checkout project-name)
COMPOSE_PROJECT_NAME=pv-test STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}"
[[ $(env_value COMPOSE_PROJECT_NAME "$dir/.env") == pv-test ]] && pass "project name: saved to .env" || fail "project name: not saved"
STUB_DB_VOLUME=1 STUB_BACKEND_LOG=/dev/null install "$dir" --yes
expect_contains "project name: re-run uses the saved name" "$calls" "label=com.docker.compose.project=pv-test"
dir=$(new_checkout project-name-bad)
COMPOSE_PROJECT_NAME='Bad Name' install "$dir" "${FRESH[@]}"
[[ $status -ne 0 ]] && pass "project name: refuses an invalid name" || fail "project name: accepted 'Bad Name'"

# --- 4e. ports already in use ---------------------------------------------------------

dir=$(new_checkout port-taken)
STUB_LISTEN='0.0.0.0:80' install "$dir" "${FRESH[@]}"
[[ $status -ne 0 ]] && pass "port taken: non-zero exit" || fail "port taken: exit 0"
expect_contains "port taken: names the port and the flags" "$out" "port 80 is already in use on this host. .env was not written"
[[ ! -e $dir/.env ]] && pass "port taken: no .env written" || fail "port taken: .env written"
expect_absent "port taken: nothing started" "$calls" "compose up"
STUB_LISTEN='0.0.0.0:80' STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --http-port 8080 --https-port 8443
[[ $status -eq 0 && $(env_value HTTP_PORT "$dir/.env") == 8080 ]] && pass "port taken: rerun with other ports installs" || { fail "port taken: rerun exit $status"; printf '%s\n' "$out" >&2; }

STUB_DB_VOLUME=1 STUB_LISTEN='*:8080' STUB_BACKEND_LOG=/dev/null install "$dir" --yes --http-port 9090
expect_contains "port taken with .env: names the keys" "$out" "/.env (and PUBLIC_URL=https://pos.example.invalid:PORT when HTTPS is not on 443) and run install.sh again"
expect_absent "port taken with .env: no flags advice" "$out" "pass --http-port"

dir=$(new_checkout port-taken-no-start)
STUB_LISTEN='0.0.0.0:443' install "$dir" "${FRESH[@]}" --no-start
[[ $status -eq 0 && -f $dir/.env ]] && pass "port taken, --no-start: only a warning" || fail "port taken, --no-start: exit $status"
expect_contains "port taken, --no-start: warned" "$out" "port 443 is already in use"
dir=$(new_checkout port-taken-dry)
STUB_LISTEN='0.0.0.0:443' install "$dir" "${FRESH[@]}" --dry-run
[[ $status -eq 0 ]] && pass "port taken, dry run: exit 0" || fail "port taken, dry run: exit $status"
expect_contains "port taken, dry run: names the flags" "$out" "pass --http-port/--https-port"

# With a bind address, only that address (or a wildcard listener) is in the way.
dir=$(new_checkout port-other-address)
STUB_LISTEN='100.64.0.1:443 127.0.0.53%lo:443' STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --https-port 192.0.2.1:443
[[ $status -eq 0 ]] && pass "port on another address: installs" || fail "port on another address: exit $status"
expect_absent "port on another address: no warning" "$out" "already in use"
for l in 192.0.2.1:443 '*:443'; do
	dir=$(new_checkout "port-same-address-${#l}")
	STUB_LISTEN=$l install "$dir" "${FRESH[@]}" --https-port 192.0.2.1:443
	[[ $status -ne 0 ]] && pass "port on $l: refused" || fail "port on $l: accepted"
done

# ss prints an IPv6-only wildcard as [::]; it does not hold an IPv4 address.
for bind in 127.0.0.1:443 0.0.0.0:443; do
	dir=$(new_checkout "port-v6only-${#bind}")
	STUB_LISTEN='[::]:443' STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --https-port "$bind"
	[[ $status -eq 0 ]] && pass "IPv6-only listener, bind $bind: installs" || fail "IPv6-only listener, bind $bind: exit $status"
done
for bind in 443 '[::1]:443'; do
	dir=$(new_checkout "port-v6only-taken-${#bind}")
	STUB_LISTEN='[::]:443' install "$dir" "${FRESH[@]}" --https-port "$bind"
	[[ $status -ne 0 ]] && pass "IPv6-only listener, bind $bind: refused" || fail "IPv6-only listener, bind $bind: accepted"
done
# Old ss versions print a dual-stack wildcard as :::443.
dir=$(new_checkout port-old-ss)
STUB_LISTEN=':::443' install "$dir" "${FRESH[@]}" --https-port 127.0.0.1:443
[[ $status -ne 0 ]] && pass "port on :::443: refused" || fail "port on :::443: accepted"

# --force with this install's Caddy running: its own ports are free to keep,
# a port another program holds is not.
dir=$(new_checkout port-force)
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}"
cp "$dir/.env" "$WORK/port-force.env"
caddy_ports='0.0.0.0:80->80/tcp, [::]:80->80/tcp, 0.0.0.0:443->443/tcp, [::]:443->443/tcp, 0.0.0.0:443->443/udp, 2019/tcp'
caddy_listen='0.0.0.0:80 [::]:80 0.0.0.0:443 [::]:443'
STUB_DB_VOLUME=1 STUB_CADDY_PORTS=$caddy_ports STUB_LISTEN="$caddy_listen 0.0.0.0:8443" install "$dir" "${FRESH[@]}" --force --https-port 8443
[[ $status -ne 0 ]] && pass "--force to a taken port: refused" || fail "--force to a taken port: exit 0"
expect_contains "--force to a taken port: names it" "$out" "port 8443 is already in use on this host. .env was not written"
cmp -s "$dir/.env" "$WORK/port-force.env" && pass "--force to a taken port: .env unchanged" || fail "--force to a taken port: .env rewritten"
expect_absent "--force to a taken port: nothing started" "$calls" "compose up"
STUB_DB_VOLUME=1 STUB_CADDY_PORTS=$caddy_ports STUB_LISTEN=$caddy_listen STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --force
[[ $status -eq 0 ]] && pass "--force on Caddy's own ports: installs" || { fail "--force on Caddy's own ports: exit $status"; printf '%s\n' "$out" >&2; }
expect_absent "--force on Caddy's own ports: no warning" "$out" "already in use"
# Caddy behind another web server, on the same port at another address.
STUB_DB_VOLUME=1 STUB_CADDY_PORTS='127.0.0.1:80->80/tcp, 127.0.0.1:8443->443/tcp' STUB_LISTEN='127.0.0.1:80 192.0.2.1:80 127.0.0.1:8443' \
	install "$dir" "${FRESH[@]}" --force --https-port 8443
[[ $status -ne 0 ]] && pass "--force to every address: another program's address refused" || fail "--force to every address: accepted"

# --- 4e2. other spellings of a line in .env ----------------------------------------------

upgrade_checkout env-spellings
STUB_DB_VOLUME=1 install "$dir" --yes
grep -vE '^(PAYVERGE_VERSION|BACKUP_UID|BACKUP_GID)=' "$dir/.env" >"$WORK/env-spellings.env"
printf '%s\n' 'export PAYVERGE_VERSION=1.0.0' 'BACKUP_UID: 4242' 'BACKUP_GID =4242' '# TLS_TERMINATION=proxy' 'exportTLS_TERMINATION=proxy' >>"$WORK/env-spellings.env"
cp "$WORK/env-spellings.env" "$dir/.env"
STUB_DB_VOLUME=1 install "$dir" --yes
[[ $status -eq 0 ]] && pass "other spellings: exit 0" || { fail "other spellings: exit $status"; printf '%s\n' "$out" >&2; }
cmp -s "$dir/.env" "$WORK/env-spellings.env" && pass "other spellings: nothing to change" || fail "other spellings: .env changed"
STUB_DB_VOLUME=1 install "$dir" --yes --version 1.1.0
[[ $status -eq 0 && $(grep PAYVERGE_VERSION= "$dir/.env") == PAYVERGE_VERSION=1.1.0 ]] && pass "other spellings: version replaced, not added" || fail "other spellings: $(grep PAYVERGE_VERSION= "$dir/.env")"
for line in '  TLS_TERMINATION=proxy' 'export TLS_TERMINATION=proxy' 'TLS_TERMINATION =proxy' 'TLS_TERMINATION: proxy'; do
	cp "$WORK/env-spellings.env" "$dir/.env"
	printf '%s\n' "$line" >>"$dir/.env"
	STUB_DB_VOLUME=1 install "$dir" --yes
	[[ $status -ne 0 ]] && pass "'$line': bind address required" || fail "'$line': bind address not checked"
	expect_contains "'$line': says why" "$out" "with a bind address"
done

# --- 4e3. an install that lives in another directory --------------------------------------

# A freshly downloaded install.sh, run with a default directory (another user,
# or sudo) that is not the live install's.
mkdir -p "$WORK/dl" "$WORK/live/payverge"
cp "$REPO/deploy/install.sh" "$WORK/dl/install.sh"
STUB_DB_VOLUME=1 STUB_PROJECT_DIRS=$WORK/live/payverge install "$WORK/dl" "${FRESH[@]}" --dir "$WORK/second/payverge" --version 1.2.0
[[ $status -ne 0 ]] && pass "installed elsewhere: refused" || fail "installed elsewhere: exit 0"
expect_contains "installed elsewhere: names the directory" "$out" "Payverge is already installed in $WORK/live/payverge"
expect_contains "installed elsewhere: says how to upgrade it" "$out" "bash $WORK/live/payverge/install.sh --version 1.2.0"
expect_absent "installed elsewhere: never suggests deleting data" "$out" "down -v"
expect_absent "installed elsewhere: nothing downloaded" "$calls" "curl "
[[ ! -e $WORK/second ]] && pass "installed elsewhere: nothing written" || fail "installed elsewhere: files written"

STUB_DB_VOLUME=1 STUB_PROJECT_DIRS=$WORK/gone/payverge install "$WORK/dl" "${FRESH[@]}" --dir "$WORK/second/payverge" --version 1.2.0
[[ $status -ne 0 ]] && pass "install directory gone: refused" || fail "install directory gone: exit 0"
expect_contains "install directory gone: names it" "$out" "started from $WORK/gone/payverge"
expect_absent "install directory gone: never suggests deleting data" "$out" "down -v"

# Containers were removed (docker compose down): only the volumes are left, and
# they may still be the restaurant's only copy.
STUB_DB_VOLUME=1 install "$WORK/dl" "${FRESH[@]}" --dir "$WORK/second/payverge" --version 1.2.0
[[ $status -ne 0 ]] && pass "database without .env: refused" || fail "database without .env: exit 0"
expect_contains "database without .env: asks for the old directory" "$out" "pass its directory with --dir"
expect_contains "database without .env: says deleting is permanent" "$out" "permanently"
expect_absent "database without .env: no delete command" "$out" "down -v"
expect_absent "database without .env: nothing downloaded" "$calls" "curl "

# The same directory through a link, and a second stack under its own name.
dir=$(new_checkout linked-dir)
ln -s "$dir" "$WORK/linked-dir-link"
STUB_PROJECT_DIRS=$WORK/linked-dir-link STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}"
[[ $status -eq 0 ]] && pass "own directory through a link: installs" || { fail "own directory through a link: exit $status"; printf '%s\n' "$out" >&2; }
dir=$(new_checkout second-stack)
COMPOSE_PROJECT_NAME=second STUB_PROJECT_DIRS=$WORK/live/payverge STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}"
[[ $status -eq 0 ]] && pass "second stack with its own project name: installs" || { fail "second stack: exit $status"; printf '%s\n' "$out" >&2; }
# With an .env the directory is an install of its own (moved, for example).
STUB_DB_VOLUME=1 STUB_PROJECT_DIRS=$WORK/live/payverge STUB_BACKEND_LOG=/dev/null install "$dir" --yes
[[ $status -eq 0 ]] && pass "moved install with its .env: runs" || fail "moved install with its .env: exit $status"

# --- 4f. --force -----------------------------------------------------------------------

dir=$(new_checkout force-pending)
COMPOSE_PROJECT_NAME=resto STUB_UP_STATUS=1 install "$dir" "${FRESH[@]}"
pending=$(env_value ADMIN_PASSWORD "$dir/.env")
[[ $status -ne 0 && -n $pending ]] && pass "--force setup: the first run failed with a password pending" || fail "--force setup: exit $status"
expect_absent "--force setup: the password was not shown" "$out" "$pending"
printf '%s\n' "$(log_line info 'ADMIN_PASSWORD ignored: o***@example.com already exists and its password is never overwritten at boot.')" >"$WORK/force.log"
cp -R "$WORK/force-pending" "$WORK/force-created"

# The failed run had created the admin.
STUB_DB_VOLUME=1 STUB_BACKEND_LOG="$WORK/force.log" install "$dir" "${FRESH[@]}" --force --http-port 8080 --https-port 8443
[[ $status -eq 0 ]] && pass "--force, admin exists: exit 0" || { fail "--force, admin exists: exit $status"; printf '%s\n' "$out" >&2; }
expect_contains "--force, admin exists: pending password shown" "$out" "  Password     $pending"
expect_contains "--force: says what is carried over" "$out" "ADMIN_PASSWORD, COMPOSE_PROJECT_NAME, DB_PASSWORD"
! grep -rqF -- "$pending" "$dir" && pass "--force: password left in no file" || fail "--force: password still in $(grep -rlF -- "$pending" "$dir")"
[[ $(env_value COMPOSE_PROJECT_NAME "$dir/.env") == resto ]] && pass "--force: project name kept" || fail "--force: project name lost"
[[ $(env_value HTTPS_PORT "$dir/.env") == 8443 ]] && pass "--force: new port written" || fail "--force: port not written"

# The failed run had not: the carried password creates it.
dir=$WORK/force-created/deploy
printf '%s\n' "$(log_line info 'Bootstrap admin o***@example.com created (user id 1)')" >"$WORK/force.log"
COMPOSE_PROJECT_NAME=other STUB_DB_VOLUME=1 STUB_BACKEND_LOG="$WORK/force.log" install "$dir" "${FRESH[@]}" --force
expect_contains "--force, admin created now: password shown" "$out" "  Password     $pending"
expect_absent "--force, admin created now: no caveat" "$out" "earlier run that did not finish"
[[ $(env_value COMPOSE_PROJECT_NAME "$dir/.env") == other ]] && pass "--force: the shell's project name wins" || fail "--force: shell project name ignored"

# After a finished install there is nothing to carry over or show.
STUB_DB_VOLUME=1 STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --force
expect_contains "--force, finished install: password unchanged" "$out" "Password     unchanged"
[[ -z $(env_value ADMIN_PASSWORD "$dir/.env") ]] && pass "--force, finished install: none written" || fail "--force, finished install: password written"

# An operator's own password is kept as written, and never shown or removed.
sed -i.old "s/^ADMIN_PASSWORD=.*/ADMIN_PASSWORD='own pa\$\$ #word'/" "$dir/.env"
STUB_DB_VOLUME=1 STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --force
[[ $(env_value ADMIN_PASSWORD "$dir/.env") == "'own pa\$\$ #word'" ]] && pass "--force, own password: kept as written" || fail "--force, own password: changed"
! grep -q '^# ADMIN_PASSWORD was generated' "$dir/.env" && pass "--force, own password: not marked as generated" || fail "--force, own password: marked"
expect_absent "--force, own password: not shown" "$out" "#word"

# Secrets the operator chose are written back as typed: without the quotes
# compose would expand $HOME and drop everything after " #".
dir=$(new_checkout force-quoted)
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}"
set_line DB_PASSWORD "'pa\$HOME #w0rd'"
set_line JWT_SECRET_KEY "'jwt\$USER-0123 #y' # mine"
set_line PLUGIN_SECRET_KEY '"plug$$ in"'
set_line MINIO_ROOT_PASSWORD "'minio #1'"
cp "$dir/.env" "$WORK/force-quoted.env"
STUB_DB_VOLUME=1 STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --force
for key in DB_PASSWORD JWT_SECRET_KEY PLUGIN_SECRET_KEY MINIO_ROOT_PASSWORD; do
	[[ $(env_value $key "$dir/.env") == "$(env_value $key "$WORK/force-quoted.env")" ]] && pass "--force: $key kept as written" || fail "--force: $key rewritten"
done
set_line DB_PASSWORD "''"
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --force
[[ $(env_value DB_PASSWORD "$dir/.env") =~ ^[0-9a-f]{48}$ ]] && pass "--force: an empty secret is generated" || fail "--force: empty secret kept"

# Every way to write a line that compose accepts is seen: the secrets the data
# depends on are carried over, not generated again.
dir=$(new_checkout force-spellings)
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}"
grep -vE '^(DB_PASSWORD|JWT_SECRET_KEY|PLUGIN_SECRET_KEY|MINIO_ROOT_PASSWORD|ADMIN_PASSWORD)=' "$dir/.env" >"$WORK/spellings.env"
# (names and values apart: a secret written out here would have to be denylisted)
printf "export %s='db #1'\n%s =jwt=1:a\n%s: plug-1\n\t %s=minio-1\n  export %s : own-1\n" \
	DB_PASSWORD JWT_SECRET_KEY PLUGIN_SECRET_KEY MINIO_ROOT_PASSWORD ADMIN_PASSWORD >>"$WORK/spellings.env"
cp "$WORK/spellings.env" "$dir/.env"
STUB_DB_VOLUME=1 STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --force
[[ $status -eq 0 ]] && pass "--force, other spellings: exit 0" || { fail "--force, other spellings: exit $status"; printf '%s\n' "$out" >&2; }
for pair in "DB_PASSWORD|'db #1'" 'JWT_SECRET_KEY|jwt=1:a' 'PLUGIN_SECRET_KEY|plug-1' 'MINIO_ROOT_PASSWORD|minio-1' 'ADMIN_PASSWORD|own-1'; do
	[[ $(env_value "${pair%%|*}" "$dir/.env") == "${pair#*|}" ]] && pass "--force, other spellings: ${pair%%|*} kept" || fail "--force, other spellings: ${pair%%|*} lost"
done

# A source install keeps building from source, with the operator's own list.
dir=$(new_checkout force-source)
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --build
for files in docker-compose.yml:docker-compose.build.yml docker-compose.yml:docker-compose.build.yml:docker-compose.override.yml; do
	set_line COMPOSE_FILE "$files"
	for flag in --force --build; do
		STUB_DB_VOLUME=1 STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" "$flag"
		[[ $status -eq 0 && $(env_value COMPOSE_FILE "$dir/.env") == "$files" ]] && pass "source install, $flag: COMPOSE_FILE kept ($files)" || fail "source install, $flag: COMPOSE_FILE=$(env_value COMPOSE_FILE "$dir/.env")"
		expect_contains "source install, $flag: images built" "$calls" "compose up -d --build --remove-orphans"
		expect_absent "source install, $flag: nothing pulled" "$calls" "compose pull"
	done
done

# --- 5. ERR trap -----------------------------------------------------------------

dir=$(new_checkout err-trap)
: >"$dir/backups" # a file where the backups directory belongs
install "$dir" "${FRESH[@]}"
[[ $status -ne 0 ]] && pass "ERR trap: non-zero exit" || fail "ERR trap: exit 0"
expect_contains "ERR trap: names the failed command" "$out" "install.sh stopped at line"
expect_contains "ERR trap: command shown" "$out" 'mkdir -p'

# --- 6. in-place version pin ----------------------------------------------------

dir=$(new_checkout in-place-latest)
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}"
[[ $status -eq 0 ]] && pass "in-place, no --version: exit 0" || { fail "in-place, no --version: exit $status"; printf '%s\n' "$out" >&2; }
[[ $(env_value PAYVERGE_VERSION "$dir/.env") == 9.8.7 ]] && pass "in-place, no --version: PAYVERGE_VERSION=9.8.7" || fail "in-place, no --version: PAYVERGE_VERSION=$(env_value PAYVERGE_VERSION "$dir/.env")"
expect_contains "in-place, no --version: looked up the newest release" "$calls" "releases/latest"

dir=$(new_checkout in-place-build)
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --build
[[ $status -eq 0 ]] && pass "in-place --build: exit 0" || { fail "in-place --build: exit $status"; printf '%s\n' "$out" >&2; }
[[ $(env_value PAYVERGE_VERSION "$dir/.env") == local ]] && pass "in-place --build: PAYVERGE_VERSION=local" || fail "in-place --build: PAYVERGE_VERSION=$(env_value PAYVERGE_VERSION "$dir/.env")"
expect_absent "in-place --build: no releases/latest curl" "$calls" "releases/latest"

# No published release yet: a clone is pointed at --build or --version, never
# told to clone again, and a dry run says a real run would stop.
dir=$(new_checkout no-release)
STUB_NO_RELEASE=1 install "$dir" "${FRESH[@]}"
[[ $status -ne 0 ]] && pass "no release, clone: non-zero exit" || fail "no release, clone: exit 0"
expect_contains "no release, clone: says there is no release" "$out" "no published release found"
expect_contains "no release, clone: suggests --build" "$out" "./deploy/install.sh --build"
expect_contains "no release, clone: suggests --version" "$out" "--version X.Y.Z"
expect_absent "no release, clone: not told to clone" "$out" "clone the repository"
expect_absent "no release, clone: nothing started" "$calls" "compose up"
dir=$(new_installed no-release-installed)
STUB_NO_RELEASE=1 install "$dir" "${FRESH[@]}"
[[ $status -ne 0 ]] && pass "no release, outside a clone: non-zero exit" || fail "no release, outside a clone: exit 0"
expect_contains "no release, outside a clone: suggests a clone and --build" "$out" "clone the repository and build from it"
dir=$(new_checkout no-release-dry)
STUB_NO_RELEASE=1 install "$dir" "${FRESH[@]}" --dry-run
[[ $status -eq 0 ]] && pass "no release, dry run: exit 0" || { fail "no release, dry run: exit $status"; printf '%s\n' "$out" >&2; }
expect_contains "no release, dry run: warns a real run stops" "$out" "so a real run stops here"
expect_contains "no release, dry run: suggests --build" "$out" "./deploy/install.sh --build"
dir=$(new_checkout release-dry)
install "$dir" "${FRESH[@]}" --dry-run
expect_contains "dry run: shows the release a real run would install" "$out" "newest release: 9.8.7"

# A leftover PAYVERGE_VERSION=local is not a pin once the images are not built.
dir=$(new_checkout local-not-building)
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --version 1.4.0 >/dev/null
sed -i.bak 's/^PAYVERGE_VERSION=.*/PAYVERGE_VERSION=local/' "$dir/.env" && rm -f "$dir/.env.bak"
STUB_DB_VOLUME=1 STUB_BACKEND_LOG=/dev/null install "$dir" --yes
[[ $(env_value PAYVERGE_VERSION "$dir/.env") == 9.8.7 ]] && pass "local without a build: resolved to the newest release" || fail "local without a build: PAYVERGE_VERSION=$(env_value PAYVERGE_VERSION "$dir/.env")"

# --- 7. public probe ----------------------------------------------------------------

dir=$(new_checkout probe-frontend)
printf '%s\n' "$(log_line info 'Bootstrap admin o***@example.com created (user id 1)')" >"$WORK/probe-frontend.log"
# The root URL fails; /api/v1/health/live does not. One try, no 2-minute wait.
PAYVERGE_PROBE_ATTEMPTS=1 STUB_BACKEND_LOG="$WORK/probe-frontend.log" STUB_CURL_FAIL='https://pos.example.invalid:443/' install "$dir" "${FRESH[@]}"
[[ $status -ne 0 ]] && pass "frontend probe: non-zero exit ($status)" || fail "frontend probe: exit 0"
expect_contains "frontend probe: summary still printed" "$out" "is not answering yet"
expect_absent "frontend probe: no success banner" "$out" "Payverge is running"
pw=$(sed -n 's/^  Password     \([A-Za-z0-9-]*\)$/\1/p' <<<"$out")
[[ $pw =~ ^[A-Za-z0-9]{5}(-[A-Za-z0-9]{5}){3}$ ]] && pass "frontend probe: admin password shown" || fail "frontend probe: admin password not shown"
expect_contains "frontend probe: names the frontend" "$out" "frontend /"
expect_absent "frontend probe: backend passed" "$out" "backend /api/v1/health/live does not answer"
# Probes that pass are the fresh-install cases above (created: exit 0).

# --- 8. release signature -----------------------------------------------------------

release_files=$WORK/release-files
release_fixture 9.8.7 "$release_files"
cat >"$STUBS/cosign" <<'EOF'
#!/bin/sh
echo "cosign $*" >>"$STUB_LOG"
exit "${STUB_COSIGN_STATUS:-0}"
EOF
chmod +x "$STUBS/cosign"

dir=$(new_installed sig-ok)
STUB_CURL_DIR=$release_files STUB_COSIGN_STATUS=0 STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --version 9.8.7
[[ $status -eq 0 ]] && pass "signature ok: exit 0" || { fail "signature ok: exit $status"; printf '%s\n' "$out" >&2; }
expect_contains "signature ok: verify-blob" "$calls" "verify-blob"
expect_contains "signature ok: certificate identity" "$calls" "--certificate-identity https://github.com/stdevMac/payverge/.github/workflows/release.yml@refs/heads/main"
expect_contains "signature ok: bundle" "$calls" "--bundle SHA256SUMS.sigstore.json"
expect_contains "signature ok: stack started" "$calls" "up -d"
expect_contains "signature ok: noted" "$out" "signature verified (cosign)"
[[ $(grep -E '^curl .*/releases/download/' <<<"$calls" | grep -vc -- ' -I ') -eq 3 ]] &&
	pass "signature ok: each file downloaded once" || fail "signature ok: unexpected downloads"

dir=$(new_installed download-drop)
: >"$WORK/curl-drop"
STUB_CURL_DROP=$WORK/curl-drop STUB_CURL_DIR=$release_files STUB_COSIGN_STATUS=0 STUB_BACKEND_LOG=/dev/null \
	install "$dir" "${FRESH[@]}" --version 9.8.7
[[ $status -eq 0 ]] && pass "download drop: installed after another try" || { fail "download drop: exit $status"; printf '%s\n' "$out" >&2; }
[[ $(grep -E '^curl .*/releases/download/' <<<"$calls" | grep -vc -- ' -I ') -eq 4 ]] &&
	pass "download drop: only the cut download repeated" || fail "download drop: unexpected downloads"

dir=$(new_installed download-missing)
STUB_CURL_FAIL='*/releases/download/*' STUB_COSIGN_STATUS=0 STUB_BACKEND_LOG=/dev/null \
	install "$dir" "${FRESH[@]}" --version 9.8.7
[[ $status -ne 0 ]] && pass "download missing: non-zero exit ($status)" || fail "download missing: exit 0"
expect_contains "download missing: says what failed" "$out" "download failed: "
expect_absent "download missing: nothing started" "$calls" "up -d"

dir=$(new_installed sig-bad)
STUB_CURL_DIR=$release_files STUB_COSIGN_STATUS=1 STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --version 9.8.7
[[ $status -ne 0 ]] && pass "signature bad: non-zero exit ($status)" || fail "signature bad: exit 0"
expect_contains "signature bad: mentions the signature" "$out" "signature check failed"
expect_absent "signature bad: nothing started" "$calls" "up -d"

rm -f "$STUBS/cosign"
dir=$(new_installed sig-required)
STUB_PATH_TAIL=$(path_without_cosign) STUB_CURL_DIR=$release_files STUB_BACKEND_LOG=/dev/null \
	install "$dir" "${FRESH[@]}" --version 9.8.7 --require-signature
[[ $status -ne 0 ]] && pass "require-signature, no cosign: non-zero exit ($status)" || fail "require-signature, no cosign: exit 0"
expect_contains "require-signature, no cosign: says to install cosign" "$out" "https://docs.sigstore.dev/cosign/system_config/installation/"
expect_contains "require-signature, no cosign: names the flag" "$out" "--require-signature"
expect_absent "require-signature, no cosign: no download" "$calls" "curl "
expect_absent "require-signature, no cosign: nothing started" "$calls" "up -d"

# --- 9. a strict umask ----------------------------------------------------------------

# Containers read these files as another user (postgres), or as a root that may
# not override file modes (caddy), so they stay world-readable whatever the
# installer's umask. .env and backups/ stay private.
mode_ok() { [[ -n $(find "$2" -prune -perm "-$1" 2>/dev/null) ]]; }
check_modes() { # check_modes NAME DIR
	local f bad=""
	for f in Caddyfile Caddyfile.cloudflare payverge.caddy cloudflare-cidrs.caddy docker-compose.yml \
		postgres/init-app-role.sql monitoring/alerts.yml demo/caddy/demo.caddy; do
		mode_ok 644 "$2/$f" || [[ ! -e $2/$f && $f == demo/* ]] || bad+=" $f"
	done
	for f in postgres backup monitoring install.sh upgrade-postgres.sh backup/backup.sh backup/restore.sh postgres/pg18-guard.sh; do
		mode_ok 755 "$2/$f" || bad+=" $f"
	done
	[[ -z $bad ]] && pass "$1: shipped files readable" || fail "$1: not readable by the containers:$bad"
	[[ -z $(find "$2/.env" "$2/backups" -prune \( -perm -040 -o -perm -004 \)) ]] && pass "$1: .env and backups/ private" || fail "$1: .env or backups/ readable by others"
}
mkdir -p "$WORK/umask-dl"
cp "$REPO/deploy/install.sh" "$WORK/umask-dl/install.sh"
(
	umask 077
	STUB_CURL_DIR=$release_files STUB_BACKEND_LOG=/dev/null install "$WORK/umask-dl" "${FRESH[@]}" --version 9.8.7 --dir "$WORK/umask-release"
	exit "$status"
) && pass "umask 077, release: exit 0" || fail "umask 077, release: non-zero exit"
check_modes "umask 077, release" "$WORK/umask-release"

# A clone made under that umask, used in place and copied with --dir.
dir=$(umask 077 && new_checkout umask-clone)
chmod -R go-rwx "$dir"
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --dir "$WORK/umask-copy"
check_modes "umask 077, copied checkout" "$WORK/umask-copy"
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}"
check_modes "umask 077, clone in place" "$dir"
# An install that is already affected heals on the next run.
chmod -R go-rwx "$dir"
STUB_BACKEND_LOG=/dev/null install "$dir" --yes
check_modes "umask 077, second run" "$dir"

# --- 10. Caddy does not start -----------------------------------------------------------

for state in exited restarting; do
	dir=$(new_checkout "caddy-$state")
	STUB_CADDY_STATE=$state install "$dir" "${FRESH[@]}"
	[[ $status -ne 0 ]] && pass "caddy $state: non-zero exit" || fail "caddy $state: exit 0"
	expect_contains "caddy $state: names Caddy" "$out" "Caddy, the web server, keeps stopping"
	expect_contains "caddy $state: its log is shown" "$out" "stub: caddy logs"
	expect_absent "caddy $state: the backend is not blamed" "$out" "the backend was not ready"
done

# --- 11. --check --------------------------------------------------------------------------

dir=$(new_checkout check)
STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --version 1.0.0
[[ $status -eq 0 ]] && pass "check: installed" || fail "check: install exit $status"
expect_contains "final message: the check, with its directory" "$out" "cd $dir && bash install.sh --check"
expect_contains "final message: save .env" "$out" "Save $dir/.env in your password manager"
[[ $(grep -cE '^  [0-9]\. ' <<<"$out") -eq 4 ]] && pass "final message: four next steps" || fail "final message: not four next steps"
tree_state() { (cd "$1" && find . -exec ls -ld {} + && find . -type f -exec cksum {} +); }
before=$(tree_state "$dir")
export STUB_DOCKER_ROOT=$WORK
# problem NAME NEEDLE NEXT: the last --check failed, named it and the next step.
problem() {
	[[ $status -eq 1 ]] && pass "check, $1: exit 1" || fail "check, $1: exit $status"
	expect_contains "check, $1: named" "$out" "$2"
	expect_contains "check, $1: next step" "$out" "next: "
	expect_contains "check, $1: command" "$out" "$3"
	expect_absent "check, $1: does not claim to work" "$out" "Payverge works."
}
install "$dir" --check
[[ $status -eq 0 ]] && pass "check: healthy exits 0" || { fail "check: healthy exits $status"; printf '%s\n' "$out" >&2; }
expect_contains "check: says it works" "$out" "Payverge works."
for item in "Docker: running" "version 1.0.0" "Containers: all 5" "Backups: " "Backend: ready" "Web address: https://pos.example.invalid" "DNS: " "Disk: "; do
	expect_contains "check: reports '$item'" "$out" "$item"
done
expect_absent "check: starts nothing" "$calls" "compose up"
expect_absent "check: pulls nothing" "$calls" "compose pull"
expect_absent "check: takes no backup" "$calls" "backup once"
expect_absent "check: asks GitHub nothing" "$calls" "releases"
STUB_ROWS='postgres|running|healthy|0 backend|restarting||1 frontend|running|healthy|0 caddy|running|healthy|0 backup|running|unhealthy|0' \
	STUB_READY_STATUS=1 install "$dir" --check
problem "backend down" "Container backend: restarting" "cd $dir && docker compose logs --tail 40 backend"
expect_contains "check, backend down: not ready" "$out" "Backend: not ready"
expect_contains "check, backup failed: named" "$out" "Backups: the last one failed or is too old"
STUB_ROWS='postgres|running|healthy|0 backend|running|healthy|0' STUB_CADDY_STATE=exited install "$dir" --check
problem "containers missing" "Container caddy: does not exist" "docker compose up -d"
expect_contains "check, caddy missing: the backend is not blamed" "$out" "Backend: not checked"
expect_absent "check, caddy missing: no wrong next step" "$out" "Backend: not ready"
STUB_ROWS=' ' install "$dir" --check
problem "stopped" "Payverge is not running" "docker compose up -d"
STUB_CURL_FAIL='https://pos.example.invalid*' install "$dir" --check
problem "HTTPS down" "https://pos.example.invalid does not answer" "docker compose logs --tail 40 caddy"
STUB_CONFIG_ERROR='required variable DB_PASSWORD is missing a value' install "$dir" --check
problem "compose refuses" "DB_PASSWORD is missing a value" "bash install.sh --check"
STUB_DAEMON_STATUS=1 install "$dir" --check
problem "no daemon" "cannot talk to the Docker daemon" "once Docker works"
STUB_FREE_KB=500000 install "$dir" --check
problem "disk full" "less than 1 GB is free" "docker image prune"
STUB_SERVICES='postgres backend frontend caddy minio minio-init' \
	STUB_ROWS='postgres|running|healthy|0 backend|running|healthy|0 frontend|running|healthy|0 caddy|running|healthy|0 minio|running|healthy|0 minio-init|exited||0' \
	install "$dir" --check
[[ $status -eq 0 ]] && pass "check: a finished minio-init is fine" || { fail "check: minio-init exit $status"; printf '%s\n' "$out" >&2; }
expect_contains "check: backups off is a warning" "$out" "Backups: off"
[[ $before == "$(tree_state "$dir")" ]] && pass "check: no file changed" || fail "check: files changed"
cp -p "$dir/.env" "$WORK/check.env"
printf 'TRUSTED_PROXY_CIDRS=0.0.0.0/0\n' >>"$dir/.env"
install "$dir" --check
problem "bad setting" "TRUSTED_PROXY_CIDRS" "docker compose up -d"
expect_absent "check, bad setting: no error prefix left" "$out" "error:"
cp -p "$WORK/check.env" "$dir/.env"
dir=$(new_checkout check-none)
install "$dir" --check
problem "nothing installed" "not installed here" "--dir DIR"
[[ ! -e $dir/.env && ! -e $dir/backups ]] && pass "check, nothing installed: nothing written" || fail "check, nothing installed: files written"
unset STUB_DOCKER_ROOT

# --- 11b. sh instead of bash -----------------------------------------------------------------

if command -v dash >/dev/null 2>&1; then
	status=0
	out=$(dash "$REPO/deploy/install.sh" --check 2>&1 </dev/null) || status=$?
	[[ $status -ne 0 ]] && pass "sh is dash: non-zero exit" || fail "sh is dash: exit 0"
	expect_contains "sh is dash: says to use bash" "$out" "Run: bash install.sh"
fi

# --- 12. a version that does not exist ------------------------------------------------------

dir=$(new_installed no-such-version)
STUB_CURL_DIR=$release_files STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --version 9.8.7
cp "$dir/.env" "$WORK/no-such-version.env"
STUB_DB_VOLUME=1 STUB_HTTP_CODE=404 install "$dir" --yes --version 9.9.0
[[ $status -ne 0 ]] && pass "unknown version: non-zero exit" || fail "unknown version: exit 0"
expect_contains "unknown version: said so" "$out" "version 9.9.0 was not found"
expect_absent "unknown version: no backup" "$calls" "backup once"
expect_absent "unknown version: no rollback text" "$out" "to roll back"
cmp -s "$dir/.env" "$WORK/no-such-version.env" && pass "unknown version: .env unchanged" || fail "unknown version: .env changed"
# Any other answer (a mirror, a proxy) does not decide: the download does.
STUB_DB_VOLUME=1 STUB_HTTP_CODE=403 STUB_CURL_DIR=$release_files install "$dir" --yes --version 9.8.7
[[ $status -eq 0 ]] && pass "other answer: goes on" || fail "other answer: exit $status"

# --- 13. the server itself --------------------------------------------------------------------

dir=$(new_checkout host-cpu)
STUB_ARCH=riscv64 install "$dir" "${FRESH[@]}"
[[ $status -ne 0 && ! -f $dir/.env ]] && pass "CPU type: stopped before .env" || fail "CPU type: exit $status"
expect_contains "CPU type: named" "$out" "riscv64"
STUB_ARCH=riscv64 STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}" --build
[[ $status -eq 0 ]] && pass "CPU type, --build: goes on" || fail "CPU type, --build: exit $status"
dir=$(new_checkout host-small)
STUB_MEM=1000000000 STUB_DOCKER_ROOT=$WORK STUB_FREE_KB=10485760 STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}"
[[ $status -eq 0 ]] && pass "small server: goes on" || fail "small server: exit $status"
expect_contains "small server: memory warning" "$out" "needs 4 GB"
expect_contains "small server: disk warning" "$out" "only 10 GB of disk is free"
STUB_DOCKER_ROOT=$WORK STUB_FREE_KB=2097152 STUB_BACKEND_LOG=/dev/null install "$dir" --yes
[[ $status -eq 0 ]] && pass "disk nearly full, installed: goes on" || fail "disk nearly full, installed: exit $status"
dir=$(new_checkout host-full)
STUB_DOCKER_ROOT=$WORK STUB_FREE_KB=2097152 install "$dir" "${FRESH[@]}"
[[ $status -ne 0 && ! -f $dir/.env ]] && pass "disk nearly full: stopped before .env" || fail "disk nearly full: exit $status"
expect_contains "disk nearly full: said so" "$out" "only 2 GB of disk is free"
dir=$(new_checkout host-unknown)
STUB_ARCH='' STUB_MEM='' STUB_DOCKER_ROOT='' STUB_BACKEND_LOG=/dev/null install "$dir" "${FRESH[@]}"
[[ $status -eq 0 ]] && pass "unknown server: goes on" || fail "unknown server: exit $status"
expect_absent "unknown server: no guess" "$out" "of memory"

# --- 14. no Docker --------------------------------------------------------------------------------

# A PATH with only the few tools install.sh needs to get that far.
bare=$WORK/bare
mkdir -p "$bare"
for tool in bash env tr dirname cat; do ln -s "$(command -v "$tool")" "$bare/$tool"; done
for os in 'ID=debian' 'ID="fedora"' 'ID=arch'; do
	printf 'NAME=x\n%s\n' "$os" >"$WORK/os-release"
	status=0
	out=$(PATH=$bare PAYVERGE_OS_RELEASE=$WORK/os-release bash "$dir/install.sh" "${FRESH[@]}" 2>&1 </dev/null) || status=$?
	[[ $status -ne 0 ]] && pass "no Docker, $os: non-zero exit" || fail "no Docker, $os: exit 0"
	page=$(tr -d '"' <<<"${os#ID=}")/
	[[ $page != arch/ ]] || page=$'\n'
	expect_contains "no Docker, $os: the right page" "$out" "https://docs.docker.com/engine/install/$page"
	expect_contains "no Docker, $os: what to do next" "$out" "run this same command again"
done

# --- 15. domains and prompts ------------------------------------------------------------------------

dir=$(new_checkout bad-domain)
for bad in 999.1.1.1 1.2.3 'my restaurant.com'; do
	install "$dir" --yes --dry-run --domain "$bad" --admin-email owner@example.com
	[[ $status -ne 0 ]] && pass "domain '$bad': refused" || fail "domain '$bad': accepted"
done
for good in 192.0.2.10 https://POS.example.com/x; do
	install "$dir" --yes --dry-run --domain "$good" --admin-email owner@example.com
	[[ $status -eq 0 ]] && pass "domain '$good': accepted" || fail "domain '$good': exit $status"
	expect_absent "domain '$good': no warning about dots" "$out" "has no dot"
done
install "$dir" --yes --dry-run --domain restaurant --admin-email owner@example.com
[[ $status -eq 0 ]] && pass "domain without a dot: accepted" || fail "domain without a dot: exit $status"
expect_contains "domain without a dot: warned" "$out" "has no dot"

# typed DIR ANSWERS [ARGS...]: run install.sh on a terminal of its own and type
# one line of ANSWERS at each prompt (a prompt ends in ": ").
typed() {
	local dir=$1 answers=$2
	shift 2
	: >"$WORK/calls"
	status=0
	out=$(PATH="$STUBS:$PATH" STUB_LOG="$WORK/calls" PAYVERGE_READY_TIMEOUT=30 python3 - "$answers" bash "$dir/install.sh" "$@" <<'EOF'
import os, pty, select, sys
answers = sys.argv[1].split("\n")
pid, fd = pty.fork()
if pid == 0:
    os.execvp(sys.argv[2], sys.argv[2:])
seen, new = b"", b""
while True:
    if not select.select([fd], [], [], 60)[0]:
        sys.stdout.write(seen.decode(errors="replace") + "\n[test: no output for 60 s]\n")
        os.kill(pid, 9)
        break
    try:
        data = os.read(fd, 4096)
    except OSError:
        data = b""
    if not data:
        break
    seen += data
    new += data
    if answers and new.rstrip(b"\r\n").endswith((b"trial: ", b"sign-in): ", b"[y]: ")):
        os.write(fd, answers.pop(0).encode() + b"\n")
        new = b""
sys.stdout.write(seen.decode(errors="replace").replace("\r\n", "\n"))
sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]) % 256)
EOF
	) || status=$?
	calls=$(cat "$WORK/calls")
}
if command -v python3 >/dev/null 2>&1; then
	dir=$(new_checkout typed)
	STUB_BACKEND_LOG=/dev/null typed "$dir" $'my restaurant.com\n  https://POS.example.invalid/ \nowner@example\nowner@example.com\ny'
	[[ $status -eq 0 ]] && pass "typos: installed in the end" || { fail "typos: exit $status"; printf '%s\n' "$out" >&2; }
	expect_contains "typos: domain explained with an example" "$out" "for example pos.example.com"
	expect_contains "typos: email explained with an example" "$out" "for example you@example.com"
	[[ $(env_value DOMAIN "$dir/.env") == pos.example.invalid && $(env_value ADMIN_EMAIL "$dir/.env") == owner@example.com ]] && pass "typos: the right values saved" || fail "typos: wrong values in .env"
	[[ $(grep -c 'Is this right' <<<"$out") -eq 1 ]] && pass "typos: confirmed once" || fail "typos: not confirmed once"
	expect_absent "prompts: demo data is not asked" "$out" "demo restaurants to explore"
	[[ -z $(env_value DEMO_DATA "$dir/.env") ]] && pass "prompts: no demo data by default" || fail "prompts: demo data on"

	dir=$(new_checkout typed-again)
	STUB_BACKEND_LOG=/dev/null typed "$dir" $'wrong.example.invalid\nowner@example.com\nn\nright.example.invalid\nowner@example.com\n'
	[[ $status -eq 0 && $(env_value DOMAIN "$dir/.env") == right.example.invalid ]] && pass "answer n: asked again" || { fail "answer n: exit $status"; printf '%s\n' "$out" >&2; }

	dir=$(new_checkout typed-never)
	typed "$dir" $'a b\na b\na b'
	[[ $status -ne 0 && ! -f $dir/.env ]] && pass "three typos: stopped, nothing written" || fail "three typos: exit $status"

	dir=$(new_checkout typed-flags)
	STUB_BACKEND_LOG=/dev/null typed "$dir" '' --domain pos.example.invalid --admin-email owner@example.com
	[[ $status -eq 0 ]] && pass "both flags on a terminal: no question" || fail "both flags on a terminal: exit $status"
	expect_absent "both flags on a terminal: not confirmed" "$out" "Is this right"
else
	[[ -z ${CI:-} ]] && pass "prompts: skipped, no python3" || fail "prompts: python3 is missing in CI"
fi

if ((failures > 0)); then
	printf '\ndeploy-install: %d check(s) failed\n' "$failures" >&2
	exit 1
fi
printf '\ndeploy-install: all checks passed\n'
