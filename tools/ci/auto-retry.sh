#!/usr/bin/env bash
# Decides whether a failed run of ci, docs or canary runs its failed jobs again, without anyone having to (retry.yml
# calls it when such a run's first or second attempt fails). A failure of the runner rather than of the change is re-run
# once: a job that never got a machine (GitHub's macOS runners have queued until GitHub gave up), or one that failed in
# a step that sets up or installs what the job needs (a package mirror, Chocolatey, Flathub, a server image, the lint
# tools: those steps are named "Install ..."). If the second attempt fails only because no job got a machine again
# (GitHub has run short of macOS machines for hours), there is a third, five minutes later; never a fourth. A failed
# test, build or gate belongs to the change and is left alone, so a flaky test still shows; so is a run whose branch has
# moved on or is gone (a re-run could cancel the newer push's run). The weekly canary is the exception: any failure
# there is re-run once, since it looks for outside changes that last. Its scheduled run reports a failed first try only
# after this second one (canary-report.sh); when the second try cannot start, this script reports it at once.
#   usage: RUN_ID=<run id> WORKFLOW=ci|docs|canary [ATTEMPT=<the attempt that failed, 1 by default>]
#          [EVENT=<the run's event>] [HEAD_SHA=... HEAD_BRANCH=...] [RUN_URL=...] [ACT=1] auto-retry.sh
# Without ACT=1 it only says what it would do (try it on any past run). Needs gh (GH_TOKEN, GH_REPO);
# its canary report needs jq (canary-report.sh).
set -euo pipefail
: "${RUN_ID:?}" "${WORKFLOW:?}"
attempt="${ATTEMPT:-1}"
here="$(dirname "$0")"

# The canary's scheduled first try failed and will not run again: open or update its issue now, so that no failure
# goes unreported (canary-report.sh, as the canary's own report job would; NO_RETRY skips its wait for this try).
report_canary() {
  [ "$WORKFLOW" = canary ] && [ "${EVENT:-}" = schedule ] && [ "$attempt" = 1 ] || return 0
  echo "the canary's failure is reported now"
  local needs="" name
  # canary-report.sh's NEEDS, as the workflow's toJSON(needs) would give it: {"<job>": {"result": "failure"}, ...}
  while IFS=$'\t' read -r _ name _; do
    [ -n "$name" ] || continue
    name="$(printf '%s' "$name" | sed 's/[\\"]/\\&/g')"
    needs="${needs:+$needs, }\"$name\": {\"result\": \"failure\"}"
  done <<< "${verdicts:-}"
  [ -n "$needs" ] || needs='"run": {"result": "failure"}'
  needs="{$needs}"
  NEEDS="$needs" NO_RETRY=1 ATTEMPT=1 REPORT="${ACT:-}" RUN_URL="${RUN_URL:-run $RUN_ID}" "$here/canary-report.sh"
}

case "$attempt" in
  1) ;;
  2) [ "$WORKFLOW" != canary ] || { echo "the canary's second try failed: it reports that itself"; exit 0; } ;;
  *) echo "attempt $attempt: no more re-runs"; exit 0 ;;
esac

# one line per job of that attempt that did not pass: NOMACHINE, ENV or OWN, the job, and why
verdicts="$(gh api --paginate "repos/{owner}/{repo}/actions/runs/$RUN_ID/attempts/$attempt/jobs?per_page=100" --jq '
  .jobs[]
  | select(.conclusion == "failure" or .conclusion == "cancelled" or .conclusion == "timed_out")
  | ([.steps[]? | select(.conclusion == "failure" or .conclusion == "cancelled" or .conclusion == "timed_out")][0].name // "") as $step
  | ([.steps[]? | select(.conclusion == "success")] | length) as $passed
  | if $passed == 0 and ($step == "" or $step == "Set up job") then "NOMACHINE\t\(.name)\tnever started (no machine)"
    elif ($step | test("^(Set up job|Install |Run actions/(checkout|setup-go|download-artifact|upload-artifact)@)")) then "ENV\t\(.name)\tfailed in: \($step)"
    else "OWN\t\(.name)\tfailed in: \($step)" end')" || { echo "could not list the run's jobs"; report_canary; exit 1; }
if [ -z "$verdicts" ]; then echo "no failed job in attempt $attempt: nothing to re-run"; report_canary; exit 0; fi
echo "$verdicts"
# A re-run of the macOS jobs test and unix runs on an Intel Mac (ci.yml), so it cannot confirm what failed on Apple
# silicon: when one of them failed its own step in a canary, the failure is reported now rather than given a second try
# that would pass it. The players job's re-runs stay on Apple silicon, so it is re-run like any other.
if [ "$WORKFLOW" = canary ] && grep -qE $'^OWN\t[^\t]*(test|unix) [(]macos' <<< "$verdicts"; then
  echo "a macOS job failed its own step: its re-run would run on an Intel Mac, which cannot confirm it; not re-run"
  report_canary
  exit 0
fi
if [ "$WORKFLOW" != canary ]; then
  if grep -q '^OWN' <<< "$verdicts"; then
    echo "a test, build or gate failed: not re-run (read the log; re-run by hand if it was a flaky test)"
    exit 0
  fi
  if [ "$attempt" = 2 ] && grep -qv '^NOMACHINE' <<< "$verdicts"; then
    echo "the second attempt failed for more than a missing machine: not re-run again"
    exit 0
  fi
  if [ "$attempt" = 2 ] && [ "${ACT:-}" = 1 ]; then echo "waiting five minutes for a machine"; sleep 300; fi
  if [ -n "${HEAD_BRANCH:-}" ] && [ -n "${HEAD_SHA:-}" ]; then
    tip="$(gh api "repos/{owner}/{repo}/branches/$HEAD_BRANCH" --jq .commit.sha 2> /dev/null)" || tip=""
    if [ -z "$tip" ]; then echo "$HEAD_BRANCH is gone (or could not be read): not re-run"; exit 0; fi
    if [ "$tip" != "$HEAD_SHA" ]; then echo "$HEAD_BRANCH has moved on to $tip: not re-run"; exit 0; fi
  fi
fi
if [ "${ACT:-}" != 1 ]; then echo "would re-run the failed jobs of run $RUN_ID (attempt $((attempt + 1)))"; exit 0; fi
if ! "$here/retry.sh" 3 20 gh run rerun "$RUN_ID" --failed; then
  echo "::error title=retry::could not re-run the failed jobs of run $RUN_ID"
  report_canary
  exit 1
fi
echo "re-running the failed jobs of run $RUN_ID (attempt $((attempt + 1)))"
