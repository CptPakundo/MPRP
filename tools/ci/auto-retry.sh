#!/usr/bin/env bash
# Decides whether a failed run of ci, docs or canary is re-run, once, without anyone having to (retry.yml calls it
# when such a run's first attempt fails). A failure of the runner rather than of the change is re-run: a job that never
# got a machine (GitHub's macOS runners have queued until GitHub gave up), or one that failed in a step that sets up or
# installs what the job needs (a package mirror, Chocolatey, Flathub, a server image, the lint tools: those steps are
# named "Install ..."). A failed test, build or gate belongs to the change and is left alone, so a flaky test still
# shows. The weekly canary is the exception: any failure there is re-run once, since it looks for outside changes that
# last, and its issue is opened only if the second try fails too (canary-report.sh).
#   usage: RUN_ID=<run id> WORKFLOW=ci|docs|canary [ACT=1] auto-retry.sh
# Without ACT=1 it only says what it would do (try it on any past run). Needs gh (GH_TOKEN, GH_REPO) and jq.
set -euo pipefail
: "${RUN_ID:?}" "${WORKFLOW:?}"
# one line per job of the first attempt that did not pass: ENV or OWN, the job, and why
verdicts="$(gh api --paginate "repos/{owner}/{repo}/actions/runs/$RUN_ID/attempts/1/jobs?per_page=100" --jq '
  .jobs[]
  | select(.conclusion == "failure" or .conclusion == "cancelled" or .conclusion == "timed_out")
  | ([.steps[]? | select(.conclusion == "failure" or .conclusion == "cancelled" or .conclusion == "timed_out")][0].name // "") as $step
  | ([.steps[]? | select(.conclusion == "success")] | length) as $passed
  | if $passed == 0 and ($step == "" or $step == "Set up job") then "ENV\t\(.name)\tnever started (no machine)"
    elif ($step | test("^(Set up job|Install |Run actions/(checkout|setup-go|download-artifact|upload-artifact)@)")) then "ENV\t\(.name)\tfailed in: \($step)"
    else "OWN\t\(.name)\tfailed in: \($step)" end')"
if [ -z "$verdicts" ]; then echo "no failed job in the first attempt: nothing to re-run"; exit 0; fi
echo "$verdicts"
if [ "$WORKFLOW" != canary ] && grep -q '^OWN' <<< "$verdicts"; then
  echo "a test, build or gate failed: not re-run (read the log; re-run by hand if it was a flaky test)"
  exit 0
fi
if [ "${ACT:-}" != 1 ]; then echo "would re-run the failed jobs of run $RUN_ID"; exit 0; fi
"$(dirname "$0")/retry.sh" 3 20 gh run rerun "$RUN_ID" --failed
echo "re-running the failed jobs of run $RUN_ID"
