# Maintaining

For maintainers: how MPRP is released, what its CI workflows and scripts do, how its screenshots are taken, how the README is previewed and how
release files are downloaded. Building, testing and running the program safely are in [development.md](development.md);
the rules for everyone are in [CONTRIBUTING.md](../CONTRIBUTING.md).

## Rules for maintainers
- **Outward-facing steps need the maintainer's go-ahead:** merging, tagging and publishing; deleting branches, releases or
  files; changing repository settings.
- **The maintainer's product decisions** are recorded in [decisions.md](decisions.md); the open ones are in the
  roadmap's [Open decisions](roadmap.md#open-decisions-the-maintainers). Don't change listed behaviour without saying which
  decision it touches.
- **Release files are only downloaded through `tools/ci/dev-download.sh`** ([how](#downloading-release-files)).
- **Dependabot pull requests** are reported (what they change, whether CI is green) and merged only with the
  maintainer's yes.
- **A release with new features** also updates the repository description and topics ([step 5](#releasing)).
- **Code signing is on hold** until a route exists that does not put a personal name in the signature
  ([decision](decisions.md#releases)).

## Releasing
One branch and one pull request per release: the change, the version bump and the release text together. Releases are
bundles: a version collects several changes, and only a fix for something broken, or a security fix, ships alone
([why](decisions.md#releases)).

Steps 1-2 are done where the change was made. Steps 3-4 (from the merge to the verify log) follow a written checklist and need only the pull request number, the
version and the maintainer's go-ahead.

1. **Branch and change.**
   - Bump `var version` in `cmd/mprp/main.go`. Nothing else carries the version: the workflows run
     `tools/ci/version.sh`, which reads it from `main.go`, works out `NEXT` (the next patch version, which the smoke
     test's self-update installs) and, on a tag, fails when the tag does not match. Docs use `X.Y.Z`.
   - Add the version's entry at the top of `internal/assets/changelog.json` (short lines, one emoji each, at most 130
     characters). The window shows it once after the update, and `TestChangelog` fails until the newest entry matches
     `main.go`.
   - That entry is also the GitHub release's text: `release.yml` renders it with `tools/relnotes` (heading, the
     entry's lines, the "Get it" footer). A release that needs more words (a security advisory) gets them in
     `.github/release-advisory.md`, which the tool inserts after the lines; delete that file in the pull request after
     the release that needed it.
   - Retake screenshots only when the part of the window they show changed ([Screenshots](#screenshots)).
2. **Check locally, then open the pull request.**
   - `go vet ./...` (also with `GOOS=linux` and `GOOS=darwin`), gofmt on LF copies, `go test -count=1 ./...` and
     `govulncheck` (a Go advisory published the same day would fail the pull request).
   - Scan the diff and new files for personal data before the first push (the command is in
     [CONTRIBUTING](../CONTRIBUTING.md#ground-rules)), and check that the commits and the tag name no personal email.
   - Push, `gh pr create --base master`, wait for CI (`gh run watch`) and read the logs to confirm the expected steps
     ran.
   - The live jobs ran when the pull request was opened. If later commits touch the engine or a player reader, run
     `ci.yml` by hand (`workflow_dispatch`) on the branch before the release.
3. **Merge, tag and publish** (with the maintainer's go-ahead).
   1. **Wait for the pull request's CI.** The repository does not require passing checks, so `gh pr merge --auto`
      would merge at once.
   2. **Merge:** `gh pr merge <n> --rebase --delete-branch`. GitHub may refuse to rebase a branch that holds merge
      commits (seen once with merged helper branches): use `--merge` then, or rebase the branch locally first.
   3. **Rename the repository first if the name changed** (repository settings; the maintainer's go-ahead). The code
      names the repository it updates from (`DefaultUpdateRepo` in `internal/store/store.go`, and the player logos'
      address), and the release workflow's first step fails unless the repository already has that name.
   4. **Tag** the merged commit with an annotated tag and push it. An annotated tag stores the tagger's name and email,
      so tag with the same neutral identity used for commits, never a personal email:
      `git -c user.name="<name>" -c user.email="<noreply address>" tag -a vX.Y.Z -m "MPRP X.Y.Z"`, then
      `git push origin vX.Y.Z`.
   5. **The release workflow** (`.github/workflows/release.yml`) checks the repository's name and the tag against
      `main.go`, runs the tests, builds the programs on Windows, Linux and macOS runners and smoke-tests each on its
      own system (Windows: tray,
      Discord pipe, resting while Discord is closed, DPI awareness, version details, autostart, a self-update against a
      fake server; macOS and Linux: the API, login item, player setup, a second start, and on macOS opening the app
      like the Finder does). It writes the `.sha256` files, adds a byte-identical copy of each program file under the
      former name for copies installed before the rename (`tools/ci/former-names.txt`, which says when they go),
      attests the builds and publishes a **draft**, then labels each former-name copy on the release page (GitHub
      shows the label in place of the file name; the program finds its file by name).
   6. **`reproduce`** rebuilds the exe and both Linux programs from the tag on another runner at the same time
      (`tools/ci/reproduce.sh`); only `verify` waits for it.
   7. **`verify`** checks that the rebuilt files' checksums equal the release's (byte for byte), then runs
      `tools/ci/verify-release.ps1` on the draft: the eighteen assets (the copies under the former name the same files
      byte for byte, with their labels), every checksum and build record, the exe's version. Only if these pass is
      the release made public (and latest). Then come the checks that need it public: that it is the latest release,
      and a real self-update from the previous release (from one of the former name: that the updated copy renames its
      file to `MPRP.exe`, about a minute after it started).
   8. **A draft that fails** stays a draft (nobody's updater sees it): fix, then delete the draft and the tag, or
      publish it by hand once checked.
      Releases are immutable: once public, a release and its tag can no longer be deleted and retagged, so a defect
      found after that means a new version ([why](decisions.md#releases)).
4. **Read the `verify` job's log** (`gh run view --log`) and report. Nothing needs re-running locally after a release.
   - **A bad release that is already public:** immutable releases fix the tag and the files, but the release can still
     be deleted (its tag name can never be used again), and its title, notes, pre-release and latest flags can still
     be edited. The program asks GitHub for the latest release, so marking the release before it as latest
     (`gh release edit vPREVIOUS --latest`) keeps it from new checks; a running copy that already found it can still
     install it until its next check (up to six hours). Deleting the bad release takes the download away as well. The fix
     ships as the next version number; copies that already updated keep what they have. Both steps are
     outward-facing: only with the maintainer's word.
   - **`verify` failed after the release was public:** read which check failed. A fault of the check itself (network,
     rate limit, runner) is followed by `gh run rerun <id> --failed` with the maintainer's word: the re-run starts
     the `verify` job again, its draft checks only read the release, and its publish step sets the same release
     public and latest again (not tried yet on an immutable release), so do not re-run after the latest flag was moved
     away. (`release` is not re-run unless
     it failed, and it refuses a public release.) A real fault in the release is the case above.
5. **Repository details.** A release with new features also updates the repository description and topics
   (`gh repo edit --description ... --add-topic ...`) so they name every player and system the program supports.

### Pitfalls
- The default branch is `master`, not `main`. Never name a branch like a tag (`v0.9.20`): `git push origin v0.9.20`
  becomes ambiguous; use `release-X.Y.Z`.
- **A rerun keeps the earlier attempts' logs.** After `gh run rerun`, read the failed attempt with
  `gh run view <id> --attempt 1 --log` (or `--log-failed`).
- A release run whose macOS job is cancelled with "not acquired by Runner" built nothing and left no draft:
  `gh run rerun <id> --failed` is the remedy. (`retry.yml` re-runs such failures of `ci`, `docs` and the canary by
  itself, and the macOS re-runs of `test` and `unix` go to an Intel Mac; never a release run: that publishes, and its
  macOS job always builds on `macos-latest`.)
- **The public `verify` stage's update check.** When GitHub's API refuses the previous release's check (rate limit),
  that release falls back to the website, and a release of the former name does not follow the website's redirect
  after a rename, so it is offered nothing. `verify-release.ps1` tries the check four times, 30 seconds apart; if it
  still fails, re-run the job later (a release run: with the maintainer's word).
- Versions stay `0.9.x`, three-part: the updater compares three numbers.

## CI workflows
The workflows are in `.github/workflows/`. **CI is the only place macOS and Linux run for real**, so read those logs
after every change that touches them. A Linux or cloud environment can run almost everything else; the tray, the
window, the registry and the Windows players need Windows.

`ci.yml` runs on every push to a branch other than `master` that changes more than documentation (top-level `.md`
files, `docs/`, issue templates); `docs.yml` covers those changes (below). A pull request from this repository is tested by its branch's push run; only pull
requests from forks are tested through the `pull_request` event. `master` is not tested on push (its commits come from
a tested branch, and the tag run tests again). A newer push cancels a run still going on the same branch.

| Job | When | What it does |
|---|---|---|
| `test` | every run | `go vet` and the tests on Linux (with `-race`), Windows and macOS |
| `lint` | every run | Linux: the gofmt gate, `govulncheck` and `staticcheck` (for Linux and `GOOS=windows`; staticcheck also `GOOS=darwin`; without ST1005, because the error texts are sentences the window shows), and `deadcode -test` (every function must be reachable from the program or a test). No job needs it, but a failing gate fails the run and the canary. |
| `windows` | after `test` | builds the exe (LF checkout, `CGO_ENABLED=0`) and runs `smoke.ps1` |
| `reproduce` | after `windows` | rebuilds the exe on Linux (`reproduce.sh`); fails unless it is the same file byte for byte |
| `unix` | after `test` | builds the Linux programs and the macOS app and runs `smoke-unix.sh` (API, login item, player setup, second start; on macOS opening the app through LaunchServices) |
| `players` | live | `live-players.sh`: real mpv, VLC (MPRIS), mpv-mpris and Celluloid on Linux; mpv and IINA (set up by the real program first) on macOS |
| `players-windows` | live | `live-windows.sh`: real PotPlayer and Kodi from Chocolatey, a generated video in each, the live engine test and `TestLivePotPlayer` |
| `servers` (plex, jellyfin, emby) | live | `live-servers.sh plex\|jellyfin\|emby`: the official images; Plex unclaimed (no account) with a stand-in player reporting through `/:/timeline`; Jellyfin and Emby through the first-run wizard with a made-up user, a stand-in player (`/Sessions/Playing`), the real sign-in (password and Quick Connect) and the live engine test |

"Live" jobs run **once per pull request** (when it is opened, reopened or marked ready), by hand (`workflow_dispatch`)
and in the canary, not on every push ([decision](decisions.md#releases)). The build-and-smoke steps are the composite
actions `.github/actions/build-windows` and `build-unix`, shared with `release.yml`.

Other workflows:
- **`docs.yml`** (every push to a branch other than `master` and every pull request, with no paths filter): runs only
  the tests that read the documentation (`TestEverySettingIsDocumented`, `TestPlayersAreNamedEverywhere`,
  `TestEveryHostIsListed`, `TestSecurityListsEveryHost`, `tools/relnotes`' tests and `tools/doclinks`, which also checks that the workflows find their scripts), because `ci.yml` skips a change
  that touches only documentation.
- **`release.yml`** (on a tag): tests, builds, smoke-tests and publishes; it does not run the lint gates (they gate the
  pull request before the merge). See [Releasing](#releasing).
- **`canary.yml`** (Mondays, and by hand): runs all of `ci.yml` (`workflow_call`) against the newest players and
  server images, mpv, VLC and Celluloid from Flathub (`live-flathub.sh`), `TestLiveCatalogs`, and `go-current.sh`
  (fails when a newer patch release of `go.mod`'s Go is out, or when that Go no longer gets security fixes).
  A failed first try runs its failed jobs once more (`retry.yml`). `canary-report.sh` opens an issue labelled `canary`
  (only on the schedule or a by-hand run with `report` ticked; a pull request that changes the canary does a dry run)
  and closes it once a run passes. On the schedule it waits for the second try, unless `retry.yml` is off; when the
  second try cannot start, `auto-retry.sh` reports the first. A by-hand run reports its first try at once. A failure
  that says a newer Go release is out needs the one-line bump of `go.mod`'s `go` line. Treat a canary issue like a
  bug report.
- **`retry.yml`** (when the first attempt of a `ci`, `docs` or `canary` run of this repository fails): runs the
  failed jobs once more when the runner failed rather than the change. What it re-runs, and when not, is in the
  header comments of `.github/workflows/retry.yml` and `tools/ci/auto-retry.sh`, which also says what it would do for
  any past run. It never re-runs a release run, which publishes.
- **macOS jobs fall back to Intel on a re-run.** `test` and `unix` start on `macos-latest` (Apple silicon),
  which GitHub has run short of for hours; every re-run of them (by `retry.yml` or by hand) runs on `macos-26-intel`,
  the same macOS from another pool of machines. The app is one program for both (`package-macos.sh`), so a re-run
  tests its Intel half. The job keeps its name (`test (macos-latest)`). When one of them fails its own step
  in a canary, that is reported at once, not re-run: an Intel re-run could not confirm what failed on Apple
  silicon. `players` always stays on `macos-latest`: it installs with Homebrew, which builds no Intel bottles any
  more, so on an Intel Mac an updated formula compiles from source and the install can pass its limit (and IINA
  mostly does not stay running there). A `players` job that got no machine is re-run (a third time if need be) like
  any other. When GitHub retires its Intel Macs, drop the fallback (`runs-on` of `test` and `unix` in `ci.yml`).
- **`downloads.yml`**: the project's own download count, written to the `stats` branch only (`master` is never written
  by a workflow); what it counts and when it runs is in the header comment of `.github/workflows/downloads.yml`. The
  README's badge shows GitHub's own count ([decision](decisions.md#releases)); the exact one is `summary.json` on
  `stats`. Development downloads are left out through the ledger
  ([dev-download.sh](#downloading-release-files)). `notCountedYet` in its summary is a recorded download GitHub has
  not counted yet (it lags by minutes); if it stays above 0, a recorded download never happened.

A Go security fix means bumping the patch version in `go.mod` alone: every `setup-go` reads `go-version-file`.

### Scripts in `tools/ci`
- `smoke.ps1`, `smoke-unix.sh`: the smoke tests (Windows: also DPI awareness, version details and resting).
- `live-players.sh`, `live-windows.sh`, `live-servers.sh` (Plex, Jellyfin, Emby), `live-flathub.sh` (canary only): the live
  jobs (the table above).
- `reproduce.sh`: rebuilds the programs from a tag and compares them byte for byte (`sums` and `same` give the release
  workflow's comparison).
- `verify-release.ps1`: checks a release, first its draft, then the public one.
- `former-names.txt`: the release file names (and environment variables) of the program's former name, which every
  release still carries for copies installed before the rename, until the maintainer drops them.
- `version.sh`: the version from `main.go` (see [Releasing](#releasing)).
- `dev-download.sh`: every development download of a release file, recorded in the ledger.
- `canary-report.sh`: the canary's issue. `go-current.sh`: the canary's check for a newer Go release.
  `package-macos.sh`: the .app.
- `retry.sh` and `apt_install` (in `lib.sh`): the installs a job makes before it tests anything, with retries (see
  [Rules for CI files](#rules-for-ci-files)). `auto-retry.sh`: which failed runs `retry.yml` runs again.
- `test-noskip.sh` (the list of tests allowed to skip, and `--only NAME` for the live tests), `lib.sh` (with `run_annotated`): see
  [Writing tests](development.md#writing-tests) and [Rules for CI files](#rules-for-ci-files).
- `windows.swift`: lists the windows on screen on macOS (counts the settings window's windows, finds the menu bar
  icon). `fake-discord.ps1`, `fake-http.ps1`: fakes for Discord and HTTP.

### Rules for CI files
- **Actions are pinned by commit** (`uses: owner/action@<sha> # vX.Y.Z`); Dependabot updates the pins. A new action
  gets the same form, and a job gets only the `permissions` it needs (workflows are read-only by default). The lint
  tools are pinned in `tools/lint/go.mod`, which Dependabot updates too (one grouped pull request).
- **Whatever a job downloads before it tests goes in a step of its own named `Install ...`,** with retries and a time
  limit on each try: Ubuntu packages through `apt_install` in `lib.sh` (three tries, no man-page index, an interrupted install
  repaired), anything else through `retry.sh TRIES PAUSE timeout SECONDS command` (macOS has no `timeout`; Homebrew
  goes without it), server images pulled ahead (`ci_image` in `lib.sh` names them). Then a download that fails for
  longer than its tries is an install failure, which `retry.yml` runs once more, and not a test failure, which it
  leaves alone. Where each try has a time limit, the step's `timeout-minutes` covers all of them (Homebrew's and
  Chocolatey's tries have none: the step's limit stops them).
- The CI scripts share `tools/ci/lib.sh` (the test video, `wait_socket`, `wait_bus`, `done_file`, `run_annotated`, `apt_install`): a shared script
  must source it. `run_annotated` fails a step whose script did not reach `done_file` when `PASSED_FILE` is set: CI
  scripts write `$PASSED_FILE` at their end and steps check it.
- The concurrency group must include the event action.

### Known flaky checks
The runner's own failures need nobody: `retry.yml` runs them once more (a macOS job that never got a machine, which
has happened most; a package mirror, Chocolatey or Flathub that hung or failed for longer than an install step's
tries). The **Chocolatey installs** in `players-windows` (TLS errors from a mirror, seen for Kodi; its feed once did
not find ffmpeg for minutes) are tried three times, a minute apart, and each try counts only when the program is really
there afterwards (choco has answered success without it); a final failure prints the install log's relevant lines.
A failed test is not re-run by itself. These have failed without a code change; read the log, then re-run once:
- The macOS **IINA pause check** in `players` timed out once (5 s) and passed on a re-run.
- `TestEpisodeWithoutTitleIsAskedAgainWhilePlaying` (it counts sends) and two timing tests each failed once in a
  full-suite run that came right after heavy work. Run the single test again before suspecting the change.

### CI lessons
- The CI scripts run on macOS, which has bash 3.2: no negative array indexes, and no `${arr[@]}` of an empty array
  under `set -u`. `defaults export <domain> -` (reading an app's settings) succeeds for apps that were never installed,
  so it proves nothing about an install.
- Chocolatey's package for PotPlayer (the live Windows job installs it from there) has a checksum that goes stale
  whenever PotPlayer replaces its installer: CI installs it with `--ignore-checksums`.
- When the live Emby job sets up its test server: Emby ignores files with "sample" in the name (the test videos are called "Example Show"); adding a library only
  checks its folders (run the `RefreshLibrary` task); `/Sessions/Playing` needs a `PlaySessionId`; its logs go to
  `/config/logs`.
- To learn a third-party server's API without an account, run its official image on a CI branch with a probe script.

## Downloading release files
Release files are only downloaded through `tools/ci/dev-download.sh`, never with a bare `gh release download`, a
browser or curl. It records the download in a ledger on the `stats` branch, so the download counter
(`.github/workflows/downloads.yml`, see [CI workflows](#ci-workflows)) leaves it out:

    tools/ci/dev-download.sh download BY TAG DIR [PATTERN]
    tools/ci/dev-download.sh record BY TAG/FILE[=N]

- `download` fetches into `DIR` (new or empty), then records it.
- `record` is for a download made another way, such as a test copy updating itself.
- `BY` says who downloaded ("release check v0.9.39 draft", "an automated agent"). It needs `gh` signed in with write access.

To check a release without downloading anything, GitHub lists each file's sha256 as `digest`
(`gh api repos/OWNER/REPO/releases/tags/vX.Y.Z`). How users check a download:
[SECURITY.md](../SECURITY.md#checking-a-download).

## Screenshots
The README's pictures (`docs/images/window-main.jpg`, `window-privacy.jpg`; `window-plex.jpg` is used by
[troubleshooting](troubleshooting.md)) are taken again when the part of the window they show changes. Build the
program, then:

    node tools/screenshots/take.js dist/MPRP.exe

It needs Node.js 22 or later and Edge or Chrome (found in the usual places; `MPRP_SHOT_BROWSER` names another one),
and writes the three pictures into `docs/images` (`--out` another folder). It starts a throwaway copy
([how](development.md#running-the-program-safely)) with a temporary data folder, no window of its own, showing on
Discord, update checks and autostart off and its players pointed nowhere, and opens the settings page in a headless
browser with a temporary profile: dark, at the program's own page size (660 x 760, from Edge's `--window-size=660,800`
in `internal/winsys/window.go`) and 800 pixels wide (800 x 921). `window-main.jpg` is the General tab with the made-up
"Sample Show" from `tools/screenshots/demo.js` (it only changes what the page is told; nothing is sent anywhere);
`window-privacy.jpg` is the Privacy tab at "Services that may see your titles", `window-plex.jpg` the end of the
Players tab. The player logos come from this checkout's `docs/players`. At the end it quits the copy and deletes both
temporary folders. JPEG quality 70 (`--quality`) keeps them near 50-65 KB each. Look at the pictures before
committing them: only made-up titles, nothing from a real library or account.

## Previewing the README
`gh api markdown -f mode=markdown -f text="$(cat README.md)"` renders it the way GitHub does. `mode=gfm` misleads: it
renders differently from the repository page.
