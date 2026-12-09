#!/usr/bin/env bash
# Runs a go test command and fails when it did not really run what it should. Two modes:
#
#   test-noskip.sh go test args...        runs it verbosely, prints only what matters (failures, skips, package
#                                         results), and fails when a test skipped that is not expected to skip on this
#                                         system: a fake Discord or player that could not start would otherwise pass
#                                         silently.
#   test-noskip.sh --only NAME go test -v ...
#                                         runs it, prints everything, and fails unless the test NAME ran and passed: a
#                                         live test that skips (its fake Discord could not start) or matches nothing
#                                         would otherwise count as a pass.
#   test-noskip.sh --print-allowed        prints the list of tests allowed to skip here, and exits.
#
# The tests that may skip on this runner's system (ci.yml and release.yml use the default mode) are listed below.
# The live tests are opt-in everywhere; on Windows the end-to-end run is Linux/macOS-only
# (the smoke test covers it there); the update rollback run is Linux-only (the Windows smoke test has its own, and
# the macOS program does not install updates itself); the data-folder copy for a held file is Windows-only (only Windows refuses that rename); the registry tests are opt-in; the program file's rename is Windows and Linux only (the macOS app does not update itself), and its read-only folder case Linux only. A new test that skips on some system belongs here.
allowed_skips() {
  live='TestLivePlayer|TestLiveJellyfin|TestLivePotPlayer|TestLiveCatalogs'
  case "${RUNNER_OS:-$(uname -s)}" in
    Windows|MINGW*|MSYS*) echo "$live|TestEndToEnd|TestEndToEndUpdateRollback|TestAutostartRegistryRoundTrip|TestAutostartMigrationRegistry|TestRenameProgramFile/a_folder_that_cannot_be_written_to" ;;
    macOS|Darwin*) echo "$live|TestEndToEndUpdateRollback|TestMoveFormerDataCopiesWhenAFileIsHeld|TestRenameProgramFile|TestRemoveFormerLeftovers|TestFollowName|TestFollowNameWaitsForAnInstall|TestAfterHandOverRenames" ;;
    *) echo "$live|TestMoveFormerDataCopiesWhenAFileIsHeld" ;;
  esac
}

if [ "${1:-}" = "--print-allowed" ]; then
  allowed_skips
  exit 0
fi

out="$(mktemp)"

if [ "${1:-}" = "--only" ]; then
  name="$2"; shift 2
  "$@" 2>&1 | tee "$out"
  code=${PIPESTATUS[0]}
  [ "$code" -eq 0 ] || exit "$code"
  if ! grep -q -- "--- PASS: $name " "$out"; then
    echo "$name did not run and pass (skipped, or no test matched)"
    exit 1
  fi
  exit 0
fi

allowed="$(allowed_skips)"
"$@" -v > "$out" 2>&1
code=$?
grep -v -E '^\s*(=== (RUN|PAUSE|CONT|NAME)|--- PASS)' "$out"
skipped="$(grep -E '^\s*--- SKIP: ' "$out" | sed -E 's/^\s*--- SKIP: ([^ ]+).*/\1/' | grep -v -x -E "${allowed}" || true)"
if [ -n "$skipped" ]; then
  echo "Unexpected skips (these tests must run here):"
  echo "$skipped"
  [ "$code" -eq 0 ] && code=1
fi
exit "$code"
