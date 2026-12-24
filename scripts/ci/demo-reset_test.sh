#!/usr/bin/env bash
# shellcheck disable=SC2015 # `[[ ... ]] && pass || fail` is the assertion style of these tests
# deploy/demo/reset-demo.sh --maintenance takes the public demo offline only
# once the snapshot is restored: a failure before the swap leaves the site
# online, a good run leaves it offline for the next --snapshot. Hermetic: a stub
# `docker` answers for Compose and keeps caddy's state in a file.
#
# Usage: scripts/ci/demo-reset_test.sh
set -Eeuo pipefail

REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
WORK=$(mktemp -d "${TMPDIR:-/tmp}/payverge-demo-reset-test.XXXXXX")
trap 'rm -rf "$WORK"' EXIT

failures=0
pass() { printf 'ok   - %s\n' "$*"; }
fail() {
	printf 'FAIL - %s\n' "$*" >&2
	sed 's/^/    | /' "$WORK/out" >&2
	failures=$((failures + 1))
}

mkdir -p "$WORK/bin" "$WORK/deploy" "$WORK/pristine"
: >"$WORK/deploy/docker-compose.yml"
cat >"$WORK/bin/docker" <<'STUB'
#!/usr/bin/env bash
# STUB_FAIL: a pattern; the first call that matches it fails.
printf '%s\n' "$*" >>"$STUB_DIR/calls"
sql=""
case "$*" in *' psql '*' -d postgres') sql=$(cat) ;; esac
if [[ -n ${STUB_FAIL:-} && "$* $sql" == *"$STUB_FAIL"* && ! -e $STUB_DIR/failed ]]; then
	: >"$STUB_DIR/failed"
	exit 1
fi
case "$*" in
'compose config') printf 'name: payverge-demo\nservices:\n  backend:\n    environment:\n      DEMO_MODE: "true"\n' ;;
*'"$POSTGRES_DB"'*) printf payverge ;;
*'"$PAYVERGE_DB_USER"'*) printf payverge ;;
'compose stop caddy') echo stopped >"$STUB_DIR/caddy" ;;
'compose up -d'*caddy*) echo running >"$STUB_DIR/caddy" ;;
'compose ps '*) echo cid ;;
'inspect '*StartedAt*) echo started-at ;;
'inspect '*) echo healthy ;;
esac
exit 0
STUB
chmod +x "$WORK/bin/docker"
(
	cd "$WORK/pristine"
	echo dump >db.dump
	echo tar >storage.tar
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum db.dump storage.tar >SHA256SUMS
	else
		shasum -a 256 db.dump storage.tar >SHA256SUMS
	fi
)

# maintenance FAIL: run --maintenance with that call failing; sets rc, caddy.
maintenance() {
	rm -f "$WORK/failed" "$WORK/pristine/.maintenance"
	echo running >"$WORK/caddy"
	: >"$WORK/calls"
	rc=0
	env PATH="$WORK/bin:$PATH" STUB_DIR="$WORK" STUB_FAIL="$1" \
		DEMO_COMPOSE_DIR="$WORK/deploy" DEMO_SNAPSHOT_DIR="$WORK/pristine" DEMO_HEALTH_TIMEOUT=10 \
		DEMO_ALERT_URL="" DEMO_RESET_LOG="" DEMO_HEALTH_URL="" \
		bash "$REPO/deploy/demo/reset-demo.sh" --maintenance >"$WORK/out" 2>&1 || rc=$?
	caddy=$(cat "$WORK/caddy")
}

# CREATE DATABASE, pg_restore, stopping caddy, stopping the apps, the swap.
for step in 'CREATE DATABASE' 'pg_restore' 'stop caddy' 'stop backend frontend' 'RENAME TO "payverge_previous"'; do
	maintenance "$step"
	[[ -e $WORK/failed && $rc == 1 && $caddy == running && ! -e $WORK/pristine/.maintenance ]] &&
		pass "'$step' fails: the demo stays online" ||
		fail "'$step' fails: exit $rc, caddy $caddy"
done

maintenance ''
[[ $rc == 0 && $caddy == stopped && $(cat "$WORK/pristine/.maintenance") == started-at ]] &&
	pass "a good run leaves the site offline, with the marker --snapshot checks" ||
	fail "good run: exit $rc, caddy $caddy"

if ((failures > 0)); then
	printf '\ndemo-reset: %d check(s) failed\n' "$failures" >&2
	exit 1
fi
printf '\ndemo-reset: all checks passed\n'
