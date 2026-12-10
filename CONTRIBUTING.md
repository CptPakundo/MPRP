# Contributing

The program is AI-generated ("vibe coded"): the code, tests and docs were written with an AI assistant (Claude) from the
maintainer's prompts and testing. Bug reports, reviews and pull requests with tests are welcome all the same.

## Quick start
1. Install [Go](https://go.dev/dl/) at the version in `go.mod` and clone the repository. The default branch is `master`.
2. Run the checks: `go vet ./...` and `go test -count=1 ./...`.
3. Build: `go build -trimpath -ldflags "-H=windowsgui -s -w -X main.version=0.0.0" -o dist/MPRP.exe ./cmd/mprp`
   (other systems: [development.md](docs/development.md#building-and-running)).
4. Before you start what you built, read [Running the program safely](docs/development.md#running-the-program-safely).
   A copy with its own data folder (`MPRP_HOME`) leaves your installed copy, Discord and players alone.

Optional tools:
- **Node.js:** `TestPageScriptParses` and `TestPageBehaviour` skip without it.
- **The lint tools** CI runs, at the versions in `tools/lint/go.mod`: `cd tools/lint && go install tool`. Run
  `govulncheck ./...` and `staticcheck -checks inherit,-ST1005 ./...`.

## How to help
- **Bugs:** use the [issue templates](https://github.com/CptPakundo/MPRP/issues/new/choose). On the Help tab, **Copy
  diagnostics** gives a report to attach. What it holds: [Troubleshooting](docs/troubleshooting.md#reporting-a-problem).
  Look through it before you post it.
- **Security problems:** report them privately ([SECURITY.md](SECURITY.md)), not in a public issue.
- **Pull requests:** keep them focused, target `master`, and update the README and `docs/` when behaviour changes. Check
  [decisions.md](docs/decisions.md) and the roadmap's [Not goals](docs/roadmap.md#not-goals) first. A change against one
  should say why.
- **AI-assisted pull requests** are welcome ([how](docs/ai.md)). Say which parts an AI wrote and what you tested for real,
  and add tests. A pull request you have not run yourself will most likely be closed. AI tools: start with
  [AGENTS.md](AGENTS.md).

## Picking up work
- **Where the work is:** the roadmap's [Next up](docs/roadmap.md#next-up), its
  [Open decisions](docs/roadmap.md#open-decisions-the-maintainers) (ask the maintainer before building),
  [Not yet tried for real](docs/how-it-works.md#not-yet-tried-for-real) (checks that need a setup you may have) and the open
  pull requests.
- **Work in progress is a branch and a pull request,** a draft is fine. Its description says what was done, what was tested
  and how (for real, against fakes, not at all), and what is next in order, so anyone can continue it. Keep it current.
- One task per branch. If you stop, say so in the pull request.

## Ground rules
- **Privacy first.** No personal data in commits, tags, code, docs, tests, screenshots or release files: no email addresses,
  local paths or user names, machine details, tokens. Commit and tag with an identity that holds no personal email: your
  GitHub noreply address (`<id>+<user>@users.noreply.github.com`, under Settings > Emails) or a project noreply address. An
  annotated tag stores the tagger's email too.
  - Scan the diff before the first push:
    `git diff origin/master | grep '^+' | grep -inE '@[a-z0-9.-]+\.[a-z]{2,}|[A-Z]:.Users|/home/|/Users/' | grep -v noreply`
    lists added lines with an email address or a home path. Read each hit.
  - `git log origin/master..HEAD --format='%an <%ae> %cn <%ce>'` shows who the commits name.
- **Generic names.** UI text, docs, code comments and new tests use made-up titles ("Sample Show S01E02", "Sample Movie
  (2020)"), never real shows, films or episode numbers. Exempt: the golden data, and real behaviour about a specific source
  (the Bulbapedia episode lists).
- **Golden data is frozen.** The recorded reference outputs in `internal/*/testdata/*.gz` were recorded once and their
  generators no longer exist. Never regenerate or "fix" them. Make the code match them.
- **Automated tests never touch a real setup.** They must not contact the real Discord, show a status for a real player, or
  change a real player's settings, the registry or `%APPDATA%`/`%LOCALAPPDATA%`. They use fakes and temporary data folders.
  By hand, never touch anyone's setup but your own, and even on your own a throwaway copy is the safe way
  ([how](docs/development.md#running-the-program-safely)).
- **The readers are read-only; real accounts stay out of tests.** Tests never sign in to a real Plex, Stremio, Jellyfin or
  Emby account or call their sign-in services; every reader has fakes. By hand, sign in only to your own account, and prefer
  a throwaway copy.
- **The player logos have fixed addresses.** Every install fetches them from `docs/players/<name>.png` on the `master`
  branch (`PlayerIconBase` in `internal/core/icons.go`). Never move, rename or delete those files, or rename `master`.
  Adding a logo is fine.
- **No regressions, no churn.** Weigh pros and cons, and don't change working behaviour for its own sake. New behaviour that
  affects existing users stays off or unchanged by default unless the maintainer decides otherwise.
- **Be exact about what was tested.** Say what ran for real, what ran against fakes, and what was not tested.
- **Test what a user or another program sees.** No test for a log line, the order of steps or a private field.
- **Docs present the program as it is now:** no history of earlier versions or former names, except where
  an old install needs it. The upstream credit to
  angeloanan/MPC-DiscordRPC stays in the README, `LICENSE` and `THIRD-PARTY-NOTICES.md`.

Maintainers have a few more rules: [maintaining.md](docs/maintaining.md#rules-for-maintainers).

## Writing
Docs, changelog and release texts stay short, for a newcomer who wants to change one thing.
- Say it once, in plain words, and link to it from other pages.
- One idea per bullet, on one line if it can be, two at most. A paragraph is three lines at most.
- Short sentences, everyday words, the reader's question first.
- Leave out history, rare cases nobody asked about, and reasons nobody would undo the thing without.
- Keep what a person needs to act, privacy and security facts, every rule and every step of a procedure.
- A table only where things are compared, with short cells. Blank lines around headings, lists and tables.
- A changelog version is at most six lines of 80 characters, each a change a user notices.

## Working on Windows
- The repository stores LF, and Git for Windows usually checks out CRLF. Convert a file back before committing if a tool
  rewrote it (`git ls-files --eol` shows both sides).
- Never `gofmt -w` a CRLF file. Check formatting on LF copies.
- Git Bash's `sed -i` strips every carriage return of a CRLF file. Use `perl -pi`, and match `\r?$` instead of `$`.
- Never write emoji or other non-ASCII text through perl escapes (`\x{...}`): it double-encodes. Use an editor or `-CSD`.
- Keep scripted edits to exact strings and `die` when a string is not found. Perl one-liners misread `$(`, `||` and Go
  backticks.
- Backslashes get lost on the way to a file, and `printf` turns `\0` into a NUL byte. Write such text with an editor or a
  quoted heredoc (`<<'EOF'`) in a script file, then grep for it.
- Read the diff after any script that rewrites many files.
