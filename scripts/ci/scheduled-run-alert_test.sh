#!/usr/bin/env bash
# Contract test for scripts/ci/scheduled-run-alert.sh. A fake `gh` on PATH
# applies the script's own --jq filter to a canned issue list and logs every
# write, so no network or token is needed.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
SCRIPT="$ROOT/scripts/ci/scheduled-run-alert.sh"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

failures=0
fail() {
	echo "FAIL: $*" >&2
	failures=$((failures + 1))
}
pass() { echo "ok: $*"; }

mkdir -p "$WORK/bin"
cat >"$WORK/bin/gh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [[ "$*" == *"issues?state=open"* ]]; then
	[[ "$FAKE_ISSUES" != FAIL ]] || exit 1
	filter=""
	while [[ $# -gt 0 ]]; do
		[[ "$1" != --jq ]] || filter="$2"
		shift
	done
	jq -r "$filter" <<<"$FAKE_ISSUES"
	exit 0
fi
printf '%s\n' "$*" >>"$FAKE_CALLS"
EOF
chmod +x "$WORK/bin/gh"

issue() { # <number> <author> <workflow in the marker>
	jq -nc --argjson n "$1" --arg u "$2" --arg w "$3" \
		'{number: $n, user: {login: $u}, body: "<!-- scheduled-run-alert: \($w) -->\nfailed"}'
}
BOT="github-actions[bot]"

# scenario <name> <expected exit> <issue list> <expected calls, one regex per line> <result>...
scenario() {
	local name="$1" want="$2" issues="$3" expected="$4"
	shift 4
	local calls="$WORK/calls" got=0 count=0 line
	: >"$calls"
	FAKE_ISSUES="$issues" FAKE_CALLS="$calls" PATH="$WORK/bin:$PATH" GH_REPO=owner/repo \
		WORKFLOW_NAME=E2E RUN_URL=https://github.example/runs/7 \
		bash "$SCRIPT" "$@" >"$WORK/out" 2>&1 || got=$?
	[[ "$got" -eq "$want" ]] || {
		fail "$name: exit $got, want $want: $(cat "$WORK/out")"
		return
	}
	while IFS= read -r line; do
		[[ -n "$line" ]] || continue
		count=$((count + 1))
		grep -Eq -- "$line" "$calls" || {
			fail "$name: no call matches /$line/: $(cat "$calls")"
			return
		}
	done <<<"$expected"
	[[ "$(grep -c '^api ' "$calls" || true)" -eq "$count" ]] || {
		fail "$name: want $count write(s): $(cat "$calls")"
		return
	}
	pass "$name"
}

OPEN='^api repos/owner/repo/issues -f title=Scheduled E2E run is failing'
COMMENT12='^api repos/owner/repo/issues/12/comments -f body=.*runs/7'
CLOSE12='^api -X PATCH repos/owner/repo/issues/12 -f state=closed'

scenario "failure opens an issue" 0 '[]' "$OPEN" success failure
scenario "a timed-out (cancelled) job counts as a failure" 0 '[]' "$OPEN" cancelled
scenario "a skipped job counts as a failure" 0 '[]' "$OPEN" success skipped
scenario "repeated failure comments on the open issue" 0 "[$(issue 12 "$BOT" E2E)]" "$COMMENT12" failure
scenario "recovery comments and closes" 0 "[$(issue 12 "$BOT" E2E)]" "$COMMENT12
$CLOSE12" success success
scenario "green with no issue writes nothing" 0 '[]' '' success
scenario "another workflow's issue is left alone" 0 "[$(issue 12 "$BOT" CI)]" '' success
scenario "an issue someone else opened with the marker is ignored" 0 "[$(issue 12 mallory E2E)]" "$OPEN" failure
scenario "an API error fails the job without writing" 1 FAIL '' failure
scenario "no results is a usage error" 2 '[]' ''

if [[ "$failures" -gt 0 ]]; then
	echo "scheduled-run-alert_test: $failures failure(s)" >&2
	exit 1
fi
echo "scheduled-run-alert_test: PASS"
