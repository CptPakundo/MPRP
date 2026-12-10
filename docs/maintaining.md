# Maintaining

For maintainers: releasing, the CI workflows, screenshots and previewing the README. Building and testing are in
[development.md](development.md). Rules for everyone are in [CONTRIBUTING.md](../CONTRIBUTING.md).

## Rules for maintainers
- **Outward-facing steps need the maintainer's go-ahead:** merging, tagging, publishing, deleting branches, releases or
  files, and changing repository settings.
- **Product decisions** are in [decisions.md](decisions.md); open ones in the roadmap's
  [Open decisions](roadmap.md#open-decisions-the-maintainers). Say which decision a change to listed behaviour touches.
- **Dependabot pull requests** are reported (what they change, whether CI is green) and merged only with the maintainer's yes.
- **A release with new features** also updates the repository description and topics ([step 5](#releasing)).
- **Code signing is on hold** until a route exists that puts no personal name in the signature
  ([decision](decisions.md#releases)).

## Releasing
One branch and one pull request per release: the change, the version bump and the release text together. Releases are bundles;
only a fix for something broken, or a security fix, ships alone ([why](decisions.md#releases)).

Steps 1 and 2 are done where the change was made. Steps 3 and 4 follow a checklist and need only the pull request number, the
version and the maintainer's go-ahead.

1. **Branch and change.**
   - Bump `var version` in `cmd/mprp/main.go`. Nothing else carries the version. Docs use `X.Y.Z`.
   - Add the version's entry at the top of `internal/assets/changelog.json` ([style](../CONTRIBUTING.md#writing)).
     `TestChangelog` fails until it matches `main.go`. It is also the release text (`tools/relnotes`).
   - A release that needs more words, such as a security advisory, puts them in `.github/release-advisory.md`. Delete that
     file in the pull request after that release.
   - Retake screenshots only when the part of the window they show changed ([Screenshots](#screenshots)).
2. **Check locally, then open the pull request.**
   - Run `go vet ./...` (also with `GOOS=linux` and `GOOS=darwin`), gofmt on LF copies, `go test -count=1 ./...` and
     `govulncheck`.
   - Scan the diff for personal data ([CONTRIBUTING](../CONTRIBUTING.md#ground-rules)). Check that no commit or tag names a
     personal email.
   - Push, run `gh pr create --base master`, wait for CI (`gh run watch`) and read the logs.
   - **Name the branch `release-X.Y.Z`.** Every push to it starts `weekly.yml`. Wait until it is green.
3. **Merge, tag and publish,** with the maintainer's go-ahead.
   1. **Wait for the pull request's CI and for `weekly.yml`.** Never use `gh pr merge --auto`: passing checks are not
      required, so it merges at once.
   2. **Merge** with `gh pr merge <n> --rebase --delete-branch`. If GitHub refuses, use `--merge`.
   3. **Rename the repository first if the name changed** (repository settings, with the go-ahead). The release workflow
      fails unless the name matches `DefaultUpdateRepo` in `internal/store/store.go`.
   4. **Tag** the merged commit with an annotated tag and push it. Use the commits' neutral identity, never a personal email:
      `git -c user.name="<name>" -c user.email="<noreply address>" tag -a vX.Y.Z -m "MPRP X.Y.Z"`, then
      `git push origin vX.Y.Z`.
   5. **The release workflow** (`release.yml`) runs by itself: it checks the name and tag, runs the tests, builds and
      smoke-tests the programs on Windows, Linux and macOS, writes the `.sha256` files and the former-name copies
      (`tools/ci/former-names.txt`), attests the builds and publishes a **draft**.
   6. **`reproduce`** rebuilds the programs from the tag on another runner (`tools/ci/reproduce.sh`).
   7. **`verify`** runs by itself and publishes only if everything passes.
      - The rebuilt files' checksums equal the release's.
      - `tools/ci/verify-release.ps1` checks the draft: the eighteen assets, every checksum and build record, the exe's version.
      - The release is made public and latest. Then a real self-update from the previous release is tried. From a former-name
        release, the updated copy must rename its file to `MPRP.exe` about a minute after it started.
   8. **A draft that fails** stays a draft, which no updater sees. To give it up, cancel a `retry` run that still waits
      (Actions > retry), delete the tag, then the draft, and fix. Without its tag no later try can publish anything.
      Once public, a release and its tag can never be deleted and retagged, so a defect means a new version
      ([why](decisions.md#releases)).
4. **Read the `verify` job's log** (`gh run view --log`) and report. Nothing needs re-running locally.
   - **A bad release that is already public:** its tag and files are fixed, but its notes and flags can be edited and it can
     be deleted (its tag name is never free again). Editing the notes of an older release while the setting is on locks it
     for good. Both steps are outward-facing: only with the maintainer's word.
     - `gh release edit vPREVIOUS --latest` keeps the bad one from new checks. A copy that already found it can still
       install it for up to six hours.
     - Deleting it takes the download away too. The fix ships as the next version.
   - **A failed release run repairs itself where it can.** `retry.yml` starts its failed jobs again, up to five times
     ([CI workflows](#ci-workflows)), and every job is safe to run twice. What is still red after that is a real fault.
5. **Repository details.** A release with new features also updates the repository description and topics
   (`gh repo edit --description ... --add-topic ...`) so they name every player and system the program supports.

### Pitfalls
- The default branch is `master`. Never name a branch like a tag (`v0.9.20`), because `git push origin v0.9.20` becomes
  ambiguous. Use `release-X.Y.Z`.
- GitHub lists each release file's sha256 as `digest` (`gh api repos/OWNER/REPO/releases/tags/vX.Y.Z`), so a file can be
  checked without downloading it. Users: [SECURITY.md](../SECURITY.md#checking-a-download).
- **The `verify` update check can fail on GitHub's rate limit:** a release of the former name then gets nothing from the
  website fallback. `verify-release.ps1` tries four times, 30 seconds apart, and `retry.yml` runs the job again later.
- Versions stay three-part `0.9.x`, because the updater compares three numbers.

## CI workflows
They are in `.github/workflows/`. Each says at its top when it runs.

| Workflow | When | What it does |
|---|---|---|
| `ci.yml` | every pull request and push to it; by hand | on Linux (with the race detector) and Windows: `go vet`, the tests, the built program started for real; `lint`: gofmt, `govulncheck`, `staticcheck` |
| `weekly.yml` | Mondays; every push to a `release-*` branch; by hand | all of `ci.yml`; macOS; real players (mpv, VLC, mpv-mpris and Celluloid on Linux; mpv and IINA on macOS); the official Plex, Jellyfin and Emby server images; one known title per keyless catalog |
| `release.yml` | a version tag | [Releasing](#releasing) |
| `retry.yml` | a run of another workflow failed | waits 1, 10, 60, 180, then 300 minutes and starts the failed jobs again |

Their scripts are in `tools/ci`. CI is the only place macOS and Linux run for real, so read the `weekly.yml` logs after a
change that touches them.

**When a run fails,** `retry.yml` restarts its failed jobs, so a machine that never came, a failed download or a hung job
needs nobody. If a job fails twice in the same step, open that step's log.
- **A test or the build fails:** fix it and push. The new commit ends the old one's retries. The first attempt's log stays
  available (`gh run view <id> --attempt 1 --log-failed`).
- **A pull request shows no run:** it conflicts with `master`. Rebase it.
- **`weekly.yml` fails and nothing changed here:** a player, server or catalog changed. Treat it as a bug report.
- **`govulncheck` names a fixed Go version:** raise the `go` line in `go.mod`. Every workflow reads it there.

**Rules for changing them**
- Pin actions by commit (`uses: owner/action@<sha> # vX.Y.Z`) and the lint tools by `tools/lint/go.mod`. Dependabot keeps
  both current.
- Give a job only the `permissions` it needs. The default is read-only.
- The scripts also run on macOS, which has bash 3.2: no associative arrays, no negative indexes, no `${arr[@]}` of an empty
  array under `set -u`.
- Run a live test through `live_test` in `tools/ci/lib.sh`, which fails when the test skips.

## Screenshots
The README's pictures (`docs/images/window-main.jpg`, `window-privacy.jpg`, and `window-plex.jpg` for
[troubleshooting](troubleshooting.md)) are retaken when the part of the window they show changes. Build the program, then:

    node tools/screenshots/take.js dist/MPRP.exe

It needs Node.js 22 or later and Edge or Chrome (`MPRP_SHOT_BROWSER` names another). It writes the pictures into
`docs/images`, or into `--out`.
- It runs a [throwaway copy](development.md#running-the-program-safely) and photographs its page in a headless browser, dark.
- `window-main.jpg` is the General tab with the made-up "Sample Show" from `tools/screenshots/demo.js`, which sends nothing.
- `window-privacy.jpg` is the Privacy tab at "Services that may see your titles". `window-plex.jpg` is the end of the
  Players tab.
- At the end it quits the copy and deletes its temporary folders.
- Look at the pictures before committing: only made-up titles, nothing from a real library or account.

## Previewing the README
`gh api markdown -f mode=markdown -f text="$(cat README.md)"` renders it as GitHub does. `mode=gfm` renders differently from
the repository page.
