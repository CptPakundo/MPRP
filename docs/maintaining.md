# Maintaining

For maintainers: how MPRP is released, what its CI workflows do, how its screenshots are taken and how the README is
previewed. Building, testing and running the program safely are in [development.md](development.md); the rules for
everyone are in [CONTRIBUTING.md](../CONTRIBUTING.md).

## Rules for maintainers
- **Outward-facing steps need the maintainer's go-ahead:** merging, tagging and publishing; deleting branches, releases or
  files; changing repository settings.
- **The maintainer's product decisions** are recorded in [decisions.md](decisions.md); the open ones are in the
  roadmap's [Open decisions](roadmap.md#open-decisions-the-maintainers). Don't change listed behaviour without saying which
  decision it touches.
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
   - **Name the branch `release-X.Y.Z`:** every push to it starts `weekly.yml` by itself, and only there do macOS, the real
     players and the real servers run before the tag. Wait until it is green.
3. **Merge, tag and publish** (with the maintainer's go-ahead).
   1. **Wait for the pull request's CI and for `weekly.yml`.** The repository does not require passing checks, so
      `gh pr merge --auto` would merge at once.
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
   8. **A draft that fails** stays a draft (nobody's updater sees it). To give it up: cancel a `retry` run that still waits
      (Actions > retry), delete the tag, then the draft, and fix. (Without its tag no later try can publish anything.)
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
   - **A failed release run repairs itself where it can:** `retry.yml` starts its failed jobs again, up to five times
     ([CI workflows](#ci-workflows)). Every job can run twice: `release` puts its files into the draft that is there and
     refuses a public release, and `verify` only reads, and leaves a release alone that is already public. What is still
     red after that is a real fault: the case above.
5. **Repository details.** A release with new features also updates the repository description and topics
   (`gh repo edit --description ... --add-topic ...`) so they name every player and system the program supports.

### Pitfalls
- The default branch is `master`, not `main`. Never name a branch like a tag (`v0.9.20`): `git push origin v0.9.20`
  becomes ambiguous; use `release-X.Y.Z`.
- GitHub lists each release file's sha256 as `digest` (`gh api repos/OWNER/REPO/releases/tags/vX.Y.Z`), so a file can be
  checked without downloading it. How users check a download: [SECURITY.md](../SECURITY.md#checking-a-download).
- **The public `verify` stage's update check.** When GitHub's API refuses the previous release's check (rate limit),
  that release falls back to the website, and a release of the former name does not follow the website's redirect
  after a rename, so it is offered nothing. `verify-release.ps1` tries the check four times, 30 seconds apart, and
  `retry.yml` runs the job again later.
- Versions stay `0.9.x`, three-part: the updater compares three numbers.

## CI workflows
The workflows are in `.github/workflows/`. Each says at its top when it runs, and its jobs read from top to bottom.

| Workflow | When | What it does |
|---|---|---|
| `ci.yml` | every pull request and each push to it; by hand on any branch | on Linux (with the race detector) and Windows: `go vet`, the tests, the program built as a release is and started for real; `lint`: gofmt, `govulncheck`, `staticcheck` |
| `weekly.yml` | Mondays; every push to a `release-*` branch; by hand on any other | all of `ci.yml`; the same on macOS; real players (mpv, VLC, mpv-mpris and Celluloid on Linux, mpv and IINA on macOS); the official Plex, Jellyfin and Emby server images; one known title in every catalog service that needs no key |
| `release.yml` | a version tag | [Releasing](#releasing) |
| `retry.yml` | a run of one of the others failed | waits (1, 10, 60, 180, then 300 minutes) and starts the failed jobs again |

Their scripts are in `tools/ci`; each says at its top what it does. CI is the only place macOS and Linux run for real,
so read the logs of `weekly.yml` after a change that touches them.

**When a run fails**, `retry.yml` starts its failed jobs again by itself, so a machine that never came (most often a Mac), a
download that failed or a job that hung needs nobody. If a job fails twice in the same step, open that step's log:
- A test or the build fails: fix it and push. The new commit ends the retries of the old one. A run that passed only at a
  later attempt says so on its page; the log of the first one is still there (`gh run view <id> --attempt 1 --log-failed`).
- A pull request shows no run at all: it conflicts with `master`. Rebase it.
- `weekly.yml` fails and nothing changed here: a player, a server or a catalog service changed. Treat it like a bug
  report. (IINA's pause check once timed out and passed on a re-run.)
- `govulncheck` names a fixed Go version: raise the `go` line in `go.mod`. Every workflow reads the version there.

**Rules for changing them**
- Actions are pinned by commit (`uses: owner/action@<sha> # vX.Y.Z`) and the lint tools by `tools/lint/go.mod`;
  Dependabot keeps both current. A job gets only the `permissions` it needs; the default is read-only.
- The scripts also run on macOS, which has bash 3.2: no associative arrays, no negative indexes, and no `${arr[@]}` of an
  empty array under `set -u`.
- A live test is run through `live_test` in `tools/ci/lib.sh`, which fails when the test skips.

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
