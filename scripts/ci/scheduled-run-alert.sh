#!/usr/bin/env bash
# Tracks failed scheduled workflow runs in one GitHub issue per workflow.
#
# The last job of ci.yml, e2e.yml and acceptance.yml calls this on scheduled
# runs only. A failed run opens the workflow's issue, or comments on the one
# already open; a green run comments on it and closes it. Without this, a red
# nightly run shows up only in the Actions tab.
#
# The issue is found by a hidden marker in its body, and only among issues the
# workflow token opened itself, so nobody else can plant one.
#
# Usage: scheduled-run-alert.sh <result>...   (the needs.*.result values)
# Env:   GH_REPO        owner/repo (required; gh reads GH_TOKEN)
#        WORKFLOW_NAME  the workflow's name, for example E2E
#        RUN_URL        link to this run
#
# Exit codes: 0 done, 1 GitHub API error, 2 usage error.
set -euo pipefail

if [[ $# -eq 0 || -z "${GH_REPO:-}" || -z "${WORKFLOW_NAME:-}" || -z "${RUN_URL:-}" ]]; then
	echo "usage: GH_REPO=owner/repo WORKFLOW_NAME=name RUN_URL=url $0 <result>..." >&2
	exit 2
fi

# Anything but success counts: a job that hits its timeout is cancelled, and a
# skipped job checked nothing.
failed=0
for result in "$@"; do
	[[ "$result" == success ]] || failed=1
done

marker="<!-- scheduled-run-alert: $WORKFLOW_NAME -->"
# The REST issues list also returns pull requests, hence the filter.
numbers="$(gh api --paginate "repos/$GH_REPO/issues?state=open&per_page=100" --jq \
	".[] | select(.pull_request == null and .user.login == \"github-actions[bot]\" and ((.body // \"\") | contains(\"$marker\"))) | .number")"
number="${numbers%%$'\n'*}"

if [[ "$failed" -eq 1 ]]; then
	if [[ -n "$number" ]]; then
		gh api "repos/$GH_REPO/issues/$number/comments" -f body="Failed again: $RUN_URL" --silent
		echo "Commented on issue #$number."
	else
		gh api "repos/$GH_REPO/issues" -f title="Scheduled $WORKFLOW_NAME run is failing" --silent \
			-f body="$marker
The scheduled $WORKFLOW_NAME run on the default branch failed: $RUN_URL

Later failures are added as comments. The next green scheduled run closes this issue."
		echo "Opened an issue."
	fi
elif [[ -n "$number" ]]; then
	gh api "repos/$GH_REPO/issues/$number/comments" -f body="Passed again: $RUN_URL" --silent
	gh api -X PATCH "repos/$GH_REPO/issues/$number" -f state=closed -f state_reason=completed --silent
	echo "Closed issue #$number."
else
	echo "Green, and no open issue."
fi
