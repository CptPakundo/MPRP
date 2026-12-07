#!/usr/bin/env bash
# Turns the weekly canary's results into one issue (label "canary"): a failed run opens it, or comments on the one that
# is still open; a run that passes again comments and closes it. Each issue names the jobs that failed and links the run.
# NEEDS is the workflow's toJSON(needs); RUN_URL links the run; ATTEMPT is the run's attempt and EVENT its event (a
# scheduled first try waits for retry.yml's second, see below); REPORT=1 acts, anything else only prints what it would
# do (a pull request that changes the canary, a run started by hand).
set -euo pipefail
failed="$(echo "$NEEDS" | jq -r 'to_entries[] | select(.value.result != "success" and .value.result != "skipped") | "- \(.key): \(.value.result)"')"
# A failed listing must not pass for "no issue is open": it would open a second issue, or never close the old one.
open="$(gh issue list --label canary --state open --json number --jq '.[0].number // empty')" || { echo "::error title=canary report::could not list the canary issues"; exit 1; }
run() { if [ "${REPORT:-}" = 1 ]; then "$@"; else printf 'would run:'; printf ' %q' "$@"; echo; fi; }

if [ -n "$failed" ] && [ "${ATTEMPT:-1}" = 1 ] && [ "${REPORT:-}" = 1 ] && [ "${EVENT:-}" = schedule ] && [ -z "${NO_RETRY:-}" ]; then
  # A scheduled first try that failed is run once more by retry.yml (auto-retry.sh) before anything is reported: one
  # failed try has mostly been a runner or a mirror, not an outside change. auto-retry.sh reports it itself when that
  # second try cannot start (NO_RETRY=1). If retry.yml is off, report now.
  state="$(gh api "repos/{owner}/{repo}/actions/workflows/retry.yml" --jq .state 2> /dev/null || true)"
  if [ "$state" = active ]; then
    printf 'The first try failed:\n%s\nretry.yml runs the failed jobs once more; the issue waits for that try.\n' "$failed"
    echo ok > "${PASSED_FILE:-/dev/null}"
    exit 0
  fi
  echo "::warning title=canary report::retry.yml is not active (${state:-unknown}): reporting the first try"
fi
if [ -n "$failed" ]; then
  body="$(printf 'The weekly canary failed (try %s): a player, server, catalog service or Go release may have changed.\n\n%s\n\nRun: %s\n' "${ATTEMPT:-1}" "$failed" "$RUN_URL")"
  echo "$body"
  if [ -n "$open" ]; then
    run gh issue comment "$open" --body "$body"
  else
    run gh label create canary --color fbca04 --description "The weekly canary found an outside change" --force
    run gh issue create --title "Weekly canary failed" --label canary --body "$body"
  fi
else
  echo "Every canary job passed."
  if [ -n "$open" ]; then
    run gh issue comment "$open" --body "The weekly canary passes again: $RUN_URL"
    run gh issue close "$open"
  fi
fi
echo ok > "${PASSED_FILE:-/dev/null}"
