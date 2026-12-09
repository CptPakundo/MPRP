#!/usr/bin/env bash
# Prints the tests that may skip on this runner's system, for test-noskip.sh (ci.yml and release.yml share it).
# The live tests are opt-in everywhere; on Windows the end-to-end run is Linux/macOS-only
# (the smoke test covers it there); the update rollback run is Linux-only (the Windows smoke test has its own, and
# the macOS program does not install updates itself); the data-folder copy for a held file is Windows-only (only Windows refuses that rename); the registry tests are opt-in; the program file's rename is Windows and Linux only (the macOS app does not update itself), and its read-only folder case Linux only. A new test that skips on some system belongs here.
live='TestLivePlayer|TestLiveJellyfin|TestLivePotPlayer|TestLiveCatalogs'
case "${RUNNER_OS:-$(uname -s)}" in
  Windows|MINGW*|MSYS*) echo "$live|TestEndToEnd|TestEndToEndUpdateRollback|TestAutostartRegistryRoundTrip|TestAutostartMigrationRegistry|TestRenameProgramFile/a_folder_that_cannot_be_written_to" ;;
  macOS|Darwin*) echo "$live|TestEndToEndUpdateRollback|TestMoveFormerDataCopiesWhenAFileIsHeld|TestRenameProgramFile|TestRemoveFormerLeftovers|TestFollowName|TestFollowNameWaitsForAnInstall|TestAfterHandOverRenames" ;;
  *) echo "$live|TestMoveFormerDataCopiesWhenAFileIsHeld" ;;
esac
