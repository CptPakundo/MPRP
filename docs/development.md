# Development

How MPRP is built, tested and kept working. For using it, see the [README](../README.md); for the rules that
apply to every change, [CONTRIBUTING.md](../CONTRIBUTING.md) (and [AGENTS.md](../AGENTS.md) for AI tools); for
releasing and screenshots, [maintaining.md](maintaining.md).

## Glossary
Terms these docs use:

| Term | Meaning |
|---|---|
| check, tick | One round of the engine's loop: ask the players, then update Discord if something changed (every `pollInterval`, 5 s by default). |
| nudge | A player event (pause, seek, new file) that brings the next check forward. |
| standby | "Discord on standby": showing is on, but nothing plays yet, so Discord has not been contacted. |
| resting | Discord is closed and no settings window is open: a check only looks whether Discord has started. |
| golden data | Recorded reference outputs in `internal/*/testdata/*.gz` that the parsers and lookups are checked against. Frozen: never regenerate it. |
| throwaway copy | A copy of the program run with a data folder of its own (`MPRP_HOME`), so it cannot touch an installed copy. See [Running the program safely](#running-the-program-safely). |
| smoke test | CI starts the real built program on its own system and checks it from outside (`tools/ci/smoke.ps1`, `smoke-unix.sh`). |
| live jobs | CI jobs that install real players and media servers on a throwaway runner and run the engine against them. |
| canary | The weekly CI run against the newest players, server images, catalog services and Go release; it opens an issue when something outside changed. |

## Building and running
The program is written in Go and uses only the standard library: one file under 10 MB (about 17 MB of memory while
running, about 3 MB while resting), no runtime, nothing to install. Building needs [Go](https://go.dev/dl/) at the
version in `go.mod` (the `go` line) and no internet beyond that.

Windows (the resource step adds the icon and version details; it is optional):

    go run ./tools/mkrsrc -version X.Y.Z -out cmd/mprp/rsrc_windows_amd64.syso
    go build -trimpath -buildvcs=false -ldflags "-H=windowsgui -s -w -X main.version=X.Y.Z" -o MPRP.exe ./cmd/mprp

`-H=windowsgui` makes it a windowed program, so no console flashes up. You can build it from any OS
(`GOOS=windows`).

Linux:

    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=X.Y.Z" -o MPRP-linux-amd64 ./cmd/mprp

macOS: the app is built on a Mac **with cgo** by `tools/ci/package-macos.sh VERSION OUTDIR` (`CGO_ENABLED=1`; both
processor types in one program, the app icon, an ad-hoc signature, a zip). The menu bar icon and the settings window
(WebKit) are in `internal/winsys/macapp_darwin.go`, which is only built with cgo. A build without cgo still runs, but
shows the settings in the browser and has no menu bar icon.

Flags of the program:

| Flag | What it does |
|---|---|
| `--background` | Start in the tray. |
| `--home <folder>` | A data folder of its own, like `MPRP_HOME`. |
| `--after-update` | Set on the copy an update started. |
| `--update-failed` | Set on the old copy that an update put back (see [Updates](#updates)). |
| `--version` | Print the version and exit. |
| `--serve` | macOS: the copy that keeps running after the app is opened (`launch_darwin.go`). |

## Running the program safely
Never touch a real setup while testing ([the rule](../CONTRIBUTING.md#ground-rules)). Use throwaway copies and the
fakes below.

- **A throwaway copy.** `MPRP_HOME=<scratch folder>` (or `--home <folder>`) gives a copy its own data folder **and
  its own autostart value name**, so it never touches an installed copy. A config such as
  `{"app":{"openWindow":false,"startPresence":false,"checkUpdates":false,"welcomeSeen":true}}` keeps it quiet.
- **Keep `checkUpdates` off in test copies.** With it on, a copy without a window installs what its update server
  offers ten seconds after its start and shows a real operating-system notification. To try the update dialog, start
  with it off, open the page, then switch it on there (that checks at once), or trigger a check through
  `api/update-check`.
- **The page.** The API port and token are in `<MPRP_HOME>/ipc.json`; the page is
  `http://127.0.0.1:<port>/?t=<token>`. (The program itself opens its window with a one-time code, `?c=`, so the token
  is not on the browser's command line; the page keeps the token in `sessionStorage` and takes it out of its address.)
  To test window states without Discord, override `window.fetch` for `/api/status` (or `/api/plex*`,
  `/api/stremio*`) in the page.
- **Showing on Discord.** `api/start` with nothing playing is safe: Discord is only contacted once something plays
  (standby). To keep a real player from being picked up, point `port` at an unused port and leave `mpvPipe` and
  `vlcPassword` empty.
- **Resting.** A throwaway copy rests whenever Discord is closed and its window is closed (no player is asked then).
  To test players with Discord closed, keep the window open.
- **Update checks.** `MPRP_UPDATE_API=http://127.0.0.1:<port>` with `tools/ci/fake-http.ps1` (on CI). On a Windows
  PC its HttpListener may be refused without admin rights; a small Go server in a scratch folder can serve the same
  three answers.
- **Other variables.** `MPRP_BROWSER=none` opens no window (tests, CI); any other value names the browser to show
  the window in (one that understands `--app`). `MPRP_FOREGROUND=1` keeps a macOS copy from handing over to a
  detached one. Each `MPRP_*` variable that is not set takes the value of its former name (`MPCRPC_*`, listed in
  `core.FormerEnv`): a copy of the former version starts the copy it updated itself to with its own environment.
- **Portable players.** Use portable builds in a scratch folder and verify their published checksums: MPC-QT
  (`portable.txt`), MPC-BE (an ini next to the exe), mpv (`portable_config\`), VLC (a `portable\` folder next to
  `vlc.exe`; start it with `--no-qt-privacy-ask`, or a first-run dialog keeps it from closing normally). Check
  `%APPDATA%`, `%LOCALAPPDATA%` and `HKCU\Software` afterwards. Make test videos with mpv's encoder from `lavfi` test
  sources, with generic names.
- **Accounts.** Never sign in to a real account ([the rule](../CONTRIBUTING.md#ground-rules)). Every reader has fakes:
  Plex in `internal/plex`, `cmd/mprp/plex_test.go` and `internal/engine/plex_test.go`; Stremio in
  `internal/stremio`, `cmd/mprp/stremio_test.go` and `internal/engine/rest_test.go`; Jellyfin / Emby in
  `internal/jellyfin`, `cmd/mprp/jellyfin_test.go` and `internal/engine/jellyfin_test.go`. A small fake server on
  127.0.0.1 can drive the window's sign-in in a throwaway copy (keep showing on Discord off).
- **Leave nothing running.** Quit test copies, stop only processes you started, delete scratch tests before a full
  test run, and check the real data folders afterwards.

### Opt-in live tests
These skip unless their variable is set. CI sets them for its throwaway players and servers.

| Test | Variables | What it does |
|---|---|---|
| `TestLivePlayer` (`internal/engine`) | `MPRP_LIVE_PLAYER` (the name shown: mpv, IINA, VLC, Celluloid, Plex, ...), `MPRP_LIVE_TITLE` | Runs the engine against a real player, with the test's own fake Discord. |
| | `MPRP_LIVE_PORT`, `MPRP_LIVE_MPV_PIPE`, `MPRP_LIVE_IINA_PIPE` | The MPC port and the mpv / IINA pipe to ask. |
| | `MPRP_LIVE_VLC_PASSWORD`, `MPRP_LIVE_VLC_PORT` | VLC's web interface. |
| | `MPRP_LIVE_KODI_PASSWORD`, `MPRP_LIVE_KODI_ADDRESS` | Kodi's web server (the address is optional). |
| | `MPRP_LIVE_PLEX_ADDRESS`, `MPRP_LIVE_PLEX_TOKEN` | A Plex server. |
| | `MPRP_LIVE_JELLYFIN_ADDRESS`, `_USER`, `_PASSWORD` | Signs in to a Jellyfin or Emby server with the password. |
| | `MPRP_LIVE_EVENTS` (`pipe`, `kodi` or `mpris`) | **Changes the player's state:** pauses the real player and wants the pause shown at once from the player's own event, then resumes it. |
| `TestLiveJellyfin` (`internal/jellyfin`) | `MPRP_LIVE_JELLYFIN_ADDRESS`, `_USER`, `_PASSWORD`, `_PRODUCT` (`Jellyfin` or `Emby`), `MPRP_LIVE_TITLE` | Signs in to a real server (a wrong password first, then the password, and Quick Connect on Jellyfin), follows what the user plays, signs out. |
| `TestLivePotPlayer` (`internal/potplayer`, Windows) | `MPRP_LIVE_POTPLAYER=1` | Asks a real PotPlayer that plays a local file and checks that it sends the file's path. |
| `TestLiveCatalogs` (`internal/artwork`) | `MPRP_LIVE_CATALOGS=1` | One long-known title per keyless catalog, through the program's own search and episode code (the canary; the real titles are kept in that file). |
| `TestAutostartRegistryRoundTrip` (`internal/autostart`, Windows) | `MPRP_TEST_REGISTRY=1` | **Touches the real setup:** writes a real `HKCU\...\Run` value (for a throwaway data folder's value name, never the plain `MPRP` one) and removes it again. |

Example: `MPRP_LIVE_PLAYER=mpv MPRP_LIVE_TITLE="Sample Movie" go test -count=1 -run TestLivePlayer -v ./internal/engine`

## Where things are

### The program: `cmd/mprp`
| File | Job |
|---|---|
| `main.go` | the command line (`startMode`), a running copy found and asked for its window, `var version` |
| `app.go` | the `app` type: the start plan (`startPlan`) and the start's steps, the quit |
| `api.go` | the local API handlers (`state`, `status`, `save`, `reset`, `start`, `stop`, `player-setup`, `diagnostics`, `update-*`, `quit`, ...) |
| `update.go` | update checks, install, automatic installs, the hand-over (`handOverTo`) |
| `selfcheck.go` | **Help > Run a check** (its lines never hold a title) |
| `window.go` | the window's state (`windowTracker`), opening it, its X (quits) and minimizing to the tray (`minimizeToTray`) |
| `tray.go` | the tray / menu bar icon, tooltip and menu, the menu's switches, and the page icon (the logo as PNG) |
| `accounts.go` | the `approval` helper the sign-ins share, the list of accounts with their common endpoints, and the shared sign-out |
| `plex.go`, `stremio.go`, `jellyfin.go` | the sign-ins |
| `logger.go` | the log |
| `launch_darwin.go` | macOS: started from the Finder, hands over to a detached `--serve` copy and leaves; gives a copy started at login a TMPDIR |
| `launch_other.go` | the same hooks as no-ops on other systems |

### Packages: `internal/`
| Package | Job |
|---|---|
| `engine` | the check loop: asks the players, builds and sends the activity, pause clearing, hide rules, preview, settings changes without a restart (`apply.go`), status for the window |
| | `engine.go` types, Start/Stop, Status · `readers.go` the table of player readers, in the order they are asked · `players.go` `fetchPlayer`, its `picker` and the players' queries · `probe.go` Run a check · `tick.go` the check and loop · `decide.go` what a check does, as a pure function (`decide`) · `build.go` the activity · `clear.go` the clears · `send.go` the send and its booking · `discord.go` · `events.go` player events · `remote.go` the Plex, Stremio and Jellyfin watchers, resting · `folder.go` the folder listing for `folderEpisodeNumbers` (read once per file, again when the folder changed) · `disc.go` a disc's own name at a drive's root (`bdmt_*.xml`, the volume label) · `stats.go` `stats.json`, counts only (taken under `e.mu`, written after it is released) |
| `core` | settings and defaults (`config.go`), file-name parsing (`parse.go`), the activity (`activity.go`), preview, privacy rules, catalog services with their ids, match names, addresses and key rule (`sources.go`), every other outside address (`hosts.go`), player logos, sites and Discord names (`icons.go`), titles written like file names (`names.go`) |
| `mpvipc`, `pipe` | mpv JSON IPC (mpv, MPC-QT, IINA); named pipes on Windows, Unix sockets elsewhere (shared with `discord`); `pipe/pipetest` is the fake Discord end (a named pipe or a Unix socket) that the `discord` and `engine` tests use |
| `mpris`, `dbus` | Linux players through MPRIS (an allowlist of video players) and their signals (`watch.go`); a minimal D-Bus client (`Receive` reads a connection in the background, for calls and signals at once); `dbus/dbustest` is a fake bus |
| `notify` | Linux: the update notices through the desktop's notification service (`org.freedesktop.Notifications` on the session bus), with the logo as pixels (the `image-data` hint); a click calls back to open the window |
| `vlchttp` | VLC's web interface, read-only |
| `potplayer` | PotPlayer (Windows): window messages from its control header `InternalSimpleCmd.h`, read-only |
| `kodi` | Kodi's JSON-RPC and its notifications on TCP 9090 (`watch.go`), read-only |
| `plex` | PIN sign-in and servers (`account.go`), the 7-day key sign-in (`jwt.go`, off by default), play notifications (`watcher.go`; the server and an address that answers in `server.go`, the event stream in `events.go`), metadata to a file-like name (`meta.go`) |
| `stremio` | link-code sign-in and sign-out (`account.go`), the library as Stremio's player updates it (`watcher.go`) |
| `jellyfin` | Jellyfin and Emby: server lookup, Quick Connect and password sign-in, sign-out (`account.go`), sessions (`watcher.go`), item to a file-like name (`meta.go`) |
| `remote` | what the three account readers share: problem texts, nil-safe log and clock, OS name, network-error wording, the same-origin redirect check, the retry waits (`Backoff`: doubled after each failure while below `RetryMax`, so 160 s at most; each watcher calls it in its own order), JSON requests (`NewJSONRequest`, the 2xx test `OK`; each service keeps its own headers and status rules) and the playback position between reports (`Position`, Plex and Jellyfin) |
| `capture` | whether Discord shares the screen (Windows, read-only; see [The stream title](#the-stream-title)) |
| `conns` | Recent connections (Privacy tab): wraps `http.DefaultTransport` and counts requests by host, in memory. A new HTTP client must keep using the default transport. |
| `proc` | starting a helper process hidden (Windows) or detached (`Detach`, `DetachVisible`: the window's browser, the macOS `--serve` copy); `Run` runs a helper command hidden, with a time limit, and gives back whether it ended without an error and its output |
| `discord` | Discord's local IPC protocol |
| `artwork`, `jsre` | catalog lookups and episode titles (`catalog` the table of catalogs and what each can do; `cache`, `fanout`, `search`, `variants`, `enrich`, `lookup`; `episodes`, `epick`; `match`, `text`; one file per catalog with its searches, season and episode lists, requests and candidates: `cat_tmdb`, `cat_imdb`, `cat_cinemeta`, `cat_tvmaze`, `cat_anilist`, `cat_kitsu`, `cat_jikan`, `cat_wiki`, `cat_bulbapedia`); a regex engine with JavaScript semantics that the matching rules rely on |
| `store`, `jsonx` | `config.json`, the window's layout and the field kinds (`schema.go`), validation by kind (`clean.go`); carrying an install's data folder over from the program's former name (`move.go`); a JSON reader/writer that keeps key order and unknown keys and prints numbers like JavaScript |
| `server`, `assets` | the local API on 127.0.0.1 (per-launch token, host check, CSP); the page (`ui.html`, `ui.css`, `ui.js` with `ui-fix.js`, `ui-panels.js`, `ui-update.js` joined into one script, embedded; its look: [design/settings-window.md](design/settings-window.md)) and `changelog.json` |
| `winsys` | the operating system; see the next table |
| `playersetup` | **Set up the player connection** (`SetUp`: `setup.go` on Windows, `unix.go` on macOS and Linux; the files it edits in `mpvconf.go`, `vlcconf.go`, `ini.go` and `plist.go`) and the running players for diagnostics (`players.go`, `RunningNames`): the only code that closes other programs and writes their settings |
| `autostart` | **Start with Windows** (macOS and Linux: at login): `Get`, `Set` and `Refresh` in `autostart.go`, the registry's Run value and Windows' own switch for it read in `registry_windows.go` (written with `reg.exe`), a LaunchAgent (macOS) or XDG autostart entry (Linux) in `loginitem.go`; carrying an entry of the former name over (`Migrate`) and following the program file's rename (`FollowRename`). A copy with its own data folder gets an entry of its own (`core.CopyName`, also the single-instance lock's and the window's taskbar name): the only code that writes the Run key and the login items |
| `diag` | **Copy diagnostics**: keeps titles and file names, leaves out folder paths, URL paths and queries, server names, sign-ins, keys and the Never show list |
| `updater` | GitHub release check, download, checksum, swap and restore of the program file |
| `logo` | the program's icon (a play triangle over a progress bar), drawn in whole numbers so every system makes the same pixels: `tools/mkico` and the macOS menu bar (`Template`) use it |

`internal/winsys`, by topic ([System-specific code](#system-specific-code) says which files are tagged and why).

| File | Job |
|---|---|
| `tray.go` (`TrayOptions`, the menu bar icon's drawing), `tray_windows.go`, `tray_other.go` | the tray (Windows), the menu bar icon (macOS) and the stand-in for the other systems |
| `win32_windows.go` | every Win32 function the package calls (the DLLs and their procs) and the numbers and structures more than one Windows file uses; a number only one feature uses stays in that feature's file |
| `system.go` | system details for diagnostics |
| `macapp_darwin.go` | macOS (cgo only): the menu bar icon, the settings window (WebKit) and the notifications (`UNUserNotificationCenter`, only as an app bundle) |
| `window.go`, `browser.go`, `browser_windows.go` | the window's browser, opening a URL or folder |
| `window_other.go` | the settings window's Windows features as no-ops on the other systems (`FocusWindow`, `NameWindow` and the like), and the `ps`-based close of the window's browser |
| `taskbar_windows.go`, `iconkeeper_windows.go`, `windowicons_windows.go` | the browser window's taskbar button gets the program's name, icon and start command (set from outside: from the first window on, a hook thread gives every taskbar window of a browser process that uses the window profile the identity and the built-in icon whenever it appears, and keeps the icon on it, through the shell hook and WinEvents, which it listens to only while a settings window is there or coming; it logs when the window first has the icon and what failed). `taskbar_windows.go` is the hook thread and its message loop, `iconkeeper_windows.go` what the keeping does with each event (every Windows call given to it, so tests use fakes), `windowicons_windows.go` the identity and the icons it sets |
| `process_windows.go`, `process_other.go` | single instance (mutex, file lock) and handing memory back (`TrimMemory`) |

### System-specific code
1. **Choose by feature.** Something every system does has one untagged entry point that picks the system once, at its
   top (`if !isWindows`, `runtime.GOOS == "darwin"`); the logic below takes `goos` as a parameter where a test needs
   another system's branch. It stays untagged so that every CI system builds, vets, lints and tests it.
2. **Build constraints only** for code that cannot compile elsewhere (Win32 through `syscall`, `Flock`, `Kill`, cgo) and
   for a feature one system alone has (the tray, the taskbar icon and window focus on Windows; the Cocoa app). The other
   systems get stand-ins for the exported entry points only.
3. **Stand-ins:** one file per constraint and topic, named `*_other.go` for `!windows`. No `_unix` names (not a
   constraint: such a file builds on Windows) and no name ending in `_<GOOS>` or `_<GOARCH>` that is not meant as one.
4. **Every constrained file carries its `//go:build` line**, also when the name says the system, so
   `grep -rn '^//go:build'` lists them all.
5. **A package's Win32 procs live in one place** (winsys: `win32_windows.go`).

### Tools and docs
| Path | Job |
|---|---|
| `tools/mkrsrc` | exe resources (version info, icon, DPI manifest) |
| `tools/mkico` | writes the icons from `internal/logo`: `internal/assets/icon.ico`, `icon-update.ico` (`-dot`), `docs/images/icon.png` (`-png`) and the macOS app icon (`-icns`); a test fails when a committed one is out of date |
| `tools/relnotes` | the release text, rendered from the changelog |
| `tools/doclinks` | only tests: every relative link and anchor in the Markdown files resolves; every script a workflow names exists |
| `tools/screenshots` | `take.js` takes the README pictures, with `demo.js`'s made-up playback ([Screenshots](maintaining.md#screenshots)) |
| `tools/downloads` | the project's own download count (on the `stats` branch; see [CI](#ci)) |
| `tools/lint` | not code: a `go.mod` that pins the lint tools CI runs (`tool` lines), so that Dependabot keeps them current |
| `tools/ci` | the CI scripts; see the list below |
| `docs/` | user docs (`how-it-works.md`, `config.md`, `troubleshooting.md`), `roadmap.md`, `decisions.md`, `ai.md`, `design/` (the window's look, and designs for coming work), `research/` (reports on Discord's card and on immutable releases), this file, `maintaining.md`, images and player logos (`players/`, named by `core/icons.go`; sources in `THIRD-PARTY-NOTICES.md`). **Every install fetches the logos from `docs/players/<name>.png` on the `master` branch** (`PlayerIconBase`): never move, rename or delete a logo or rename `master`; adding one is fine |

`tools/ci`:
- `smoke.ps1`, `smoke-unix.sh`: the smoke tests (Windows: also DPI awareness, version details and resting).
- `live-players.sh`, `live-windows.sh`, `live-plex.sh`, `live-jellyfin.sh`, `live-flathub.sh` (canary only): the live
  jobs.
- `reproduce.sh`: rebuilds the programs from a tag and compares them byte for byte (`sums` and `same` give the release
  workflow's comparison).
- `verify-release.ps1`: checks a release, first its draft, then the public one.
- `former-names.txt`: the release file names (and environment variables) of the program's former name, which every
  release still carries for copies installed before the rename, until the maintainer drops them.
- `version.sh`: the version from `main.go` (see [maintaining.md](maintaining.md#releasing)).
- `dev-download.sh`: every development download of a release file, recorded in the ledger.
- `canary-report.sh`: the canary's issue. `go-current.sh`: the canary's check for a newer Go release.
  `package-macos.sh`: the .app.
- `apt-install.sh` and `retry.sh`: the installs a job makes before it tests anything, with retries (see
  [Rules for CI files](#rules-for-ci-files)). `auto-retry.sh`: which failed runs `retry.yml` runs again.
- `test-noskip.sh` (the list of tests allowed to skip, and `--only NAME` for the live tests), `run-annotated.sh`, `lib.sh`: see
  [Writing tests](#writing-tests) and [Rules for CI files](#rules-for-ci-files).
- `windows.swift`: lists the windows on screen on macOS (counts the settings window's windows, finds the menu bar
  icon). `fake-discord.ps1`, `fake-http.ps1`: fakes for Discord and HTTP.

## How players are read
`engine.fetchPlayer` asks the players in the order of the table `readers` (`engine/readers.go`), which Run a check
(`Probe`) and the log line "Looking for a player on ..." follow too:
1. the MPC web interface (`/variables.html` on `port`; `core.PlayerOf` names MPC-HC, MPC-BE or MPC-QT)
2. MPC-QT's always-on pipe `cmdrkotori.mpc-qt.mpv`
3. mpv's pipe (`mpvPipe`)
4. macOS: IINA's socket (`iinaPipe`, an mpv option in IINA's settings)
5. VLC's web interface (`vlcPort`, only when `vlcPassword` is set)
6. Linux: MPRIS players on the session bus (`mpris`; `engine.HasMPRIS`)
7. Windows: PotPlayer's windows (its documented WM_USER messages; the path comes back as WM_COPYDATA)
8. Kodi's JSON-RPC web server (`kodiAddress`, only when `kodiPassword` is set)
9. Plex, Stremio and last Jellyfin / Emby, each only while signed in (`plexToken`, `stremioKey`, `jellyfinToken`)

The first player that plays a video wins, then the first that plays music, then the first that is paused, then the
first that answers ([users' view](how-it-works.md#players-in-detail)). A new player is asked after the existing ones,
and MPC-HC behaves as before ([decision](decisions.md#behaviour)). A song (`core.IsAudioFile`: `.mp3`, `.flac`, ...) is
shown as "Listening to" (`core.Listening`) with its file name (`core.MusicMedia`), never looked up and not counted in
the stats. MPRIS only reads players on the allowlist in `internal/mpris`: music players and browsers offer MPRIS too and
must never show as "Watching". MPC-QT's pipe is only asked, never watched.

On macOS and Linux a bare pipe name is a socket in `os.TempDir()` (`pipe.Path`; `~/` is expanded). A copy started at
login on macOS gets TMPDIR from `getconf DARWIN_USER_TEMP_DIR`, because launchd sets none and that folder is where
Discord, IINA and MPC-QT put their sockets.

**Player events** (`engine/events.go`) wake the loop early (a nudge: 250 ms later, at most every 4 s); the check still
reads what plays.
- mpv and IINA: `mpvipc.Watch`, a second IPC connection that observes `pause` and listens for seek and file events. On
  Windows `pipe.Dial` waits up to a second for a pipe whose instances are all taken (the check and the watch can
  connect at the same moment).
- MPRIS players: `mpris.Watch`, D-Bus `PropertiesChanged` and `Seeked` signals.
- Kodi: `kodi.Watch`, its JSON-RPC over TCP on port 9090 (on by default in Kodi).
- Tests set `Options.KodiEvents` and `Options.MPRISBus`, so no real Kodi or bus is reached.

### Plex
- **Sign-in** (`cmd/mprp/plex.go`): a token through a plex.tv PIN the user approves in their browser; the
  window never receives the token.
- **Server:** the watcher looks the chosen server up on plex.tv (`clients.plex.tv/api/v2/resources`, or uses
  `plexAddress`) and checks `/identity` without the token. The token goes only to the server that answered with the
  chosen id; a shared server gets its own `accessToken`, never the account's.
- **Playback:** Server-Sent Events from `/:/eventsource/notifications?filters=playing` (a
  `PlaySessionStateNotification` per player report, every few seconds). Titles come from `/library/metadata/<ratingKey>`
  and are written like a file name ("Sample Show - S01E02 - Title", "Sample Movie (2020)") so the usual parsing and
  lookups apply. On a server the user owns, only their own sessions count (`/status/sessions`: user 1 or the account
  id); music and photos are skipped.
- **`plexJwt`** (off by default, `config.json` only): Plex's newer 7-day tokens (`jwt.go`, as developer.plex.tv's
  "Authenticating with Plex" describes). An Ed25519 key per install (`plexKey`, a secret); its JWK is sent with the PIN
  to `clients.plex.tv/api/v2/pins`; the token is collected with a signed device JWT and renewed (`/api/v2/auth/nonce`,
  then `/api/v2/auth/token`) two days before it runs out (`plexAccount.keepFresh`, hourly). Only tested against a
  fake plex.tv; turn it on by default only after a real sign-in has been tried with the maintainer's OK.

### Stremio
- **Sign-in:** the account's key through a link code (`link.stremio.com/api/v2/create` and `read`, the TV apps'
  sign-in; only an https stremio.com page is ever opened). Sign-out and Restore defaults call
  `api.strem.io/api/logout`.
- **Playback:** Stremio has no "now playing" API. The watcher polls `datastoreMeta` (every library entry's mtime) every
  20 s and fetches changed entries with `datastoreGet`.
- Stremio's player (stremio-core) pushes the entry on load, pause, resume and stop, and while it plays once
  `PUSH_TO_LIBRARY_EVERY` has passed since the last regular push (90 s up to core 0.65.0, 180 s from 0.65.1; the extra
  pushes do not move that timer).
- A push with the time moved on before the next regular one is due is a pause or stop (status taken down); one with the
  time unchanged is a start or resume. The watcher learns each player's interval from its pushes (`judge`); no push for
  the interval plus about 55 s (180 s unless 90 s was learned) means it stopped.
- The API was learned from stremio-core's source and unit tests; there is no live test.

### Jellyfin and Emby
- **Server:** the user types its address on the Players tab; `/System/Info/Public` says which it is (Emby may answer
  only under `/emby`, which is then kept in `jellyfinAddress`).
- **Sign-in:** Jellyfin uses Quick Connect (`/QuickConnect/Initiate`, `Connect`, `/Users/AuthenticateWithQuickConnect`;
  the user enters the code in a Jellyfin app). Emby, or Quick Connect off: `/Users/AuthenticateByName` (the password is
  passed on once, never kept). Sign-out and Restore defaults call `/Sessions/Logout`.
- **Headers:** every request carries `Authorization: MediaBrowser ...` (Jellyfin 12 ignores the legacy headers by
  default) and `X-Emby-Authorization` / `X-Emby-Token` (Emby).
- **Playback:** `GET /Sessions` every 5 s; only the signed-in user's sessions count (`UserId`). The position is moved on
  by the server's `Date` minus `LastPlaybackCheckIn` (Emby sends no check-in time: an unchanged report keeps its first
  time base).
- Error messages never carry the server's address (`jellyfin.Reason`).

### Known quirks
- MPC-QT's web page reports a meaningless `playbackRate` (its pipe is preferred) and reports seeking as state 3
  (treated as playing).
- VLC 3 rounds `time` to whole seconds (position x length is used); VLC 4 uses a flat playlist.
- With the default app name, the tooltip names mpv and VLC as themselves, and the default corner icon (MPC's logo) is
  left out for players outside the MPC family.
- The default Discord application (`clientId`, `core.DefaultClientID`) is the project's own, registered by the
  maintainer and named MPRP: every install depends on it. Installs from before saved the former default, the upstream
  project's application (`core.FormerClientID`); `store.settingsObj` reads it as the current one. The former
  application held only a few images (`default`, `pause_small`, `play_small`, `stop_small` and `mpcbe_logo`, checked
  2026-11-21) and the new one none; the player logos, the MPC family's too, are fetched from `docs/players` (below).

### Set up the player connection
`playersetup.SetUp`:
- **MPC-HC, MPC-BE:** web interface on (registry and ini; they are closed and reopened after the user confirms), and
  this-PC-only when the button switches it on.
- **mpv:** `input-ipc-server` in the `mpv.conf` it reads (a name the user set is kept and adopted).
- **VLC:** `extraintf=http`, a password and `http-host=127.0.0.1` in the `vlcrc` it reads (an existing password and
  port are kept and adopted). VLC is closed and reopened only if something must change, because it rewrites `vlcrc` on
  exit.
- **MPC-QT** needs nothing.

On macOS and Linux (`playersetup.setUpUnix`):
- **mpv:** the full socket path in `~/.config/mpv/mpv.conf`.
- **IINA:** `enableAdvancedSettings` and an `input-ipc-server` row in `userOptions` through
  `defaults write com.colliderli.iina` (an existing row is kept and adopted; IINA is not closed, the user reopens it).
- **VLC on macOS:** as on Windows, in `~/Library/Preferences/org.videolan.vlc/vlcrc` (closed with AppleScript, reopened
  with `open -b`).
- **Linux:** VLC and the other MPRIS players need nothing.

## The engine
**Resting** (`engine.rest`): while Discord's IPC endpoint is absent (`pipe.Exists`: a directory query on Windows, a
stat elsewhere; never a connection) and no settings window holds `/api/alive` (`server.Options.OnWindow` ->
`engine.Options.MayRest`), a check asks no player, the Plex, Stremio and Jellyfin watchers are stopped, and `OnRest`
(`winsys.TrimMemory`) hands memory back. A window opening calls `engine.Wake`. Tests get no resting unless they set
`MayRest`.

**Settings changes** (`apply.go`, `ApplySettings`): the run goes on, and only what the changed settings reach is
redone, so the status does not blink, the pause clock stays, and Discord's connection stays open. Each field of
`core.Config` says its reach in a `reach` tag:

| Reach | Redone | Settings |
|---|---|---|
| `check` | nothing: the next check reads it, and the status is sent again | the look (`activityType`, `titleAsName`, `streamTitle`, the progress bar, `pauseClearMinutes`, the file-name cleanup, `episodeInDetails`, `folderEpisodeNumbers`, `useFolderName`, the Discord art names), `pollInterval` |
| `lookups` | the cover and title finder is made again (lookups under way end quietly) | every setting `internal/artwork` reads (the catalogs, sources, aliases, overrides, `tmdbApiKey`, `richInfo`, the links, episode titles), the catalog addresses, `hideTitle`, `hideFiles` |
| `players` | the player watch and the Plex, Stremio, Jellyfin and Emby watchers start again | the players' ports, pipes and passwords, `mpris`, `plexAddress`, the sign-ins (`plexToken`, `stremioKey`, `jellyfinToken`) and the accounts they follow |
| `discord` | the connection is let go (its status cleared); the next check connects again | `clientId` |
| `none` | nothing | names for the window (`plexUser`, `plexServerName`, `jellyfinUserName`, `jellyfinServerName`), `plexJwt`, `plexKey` |

The screen-share watch starts or stops when `streamTitle` turns to or from "auto". No setting restarts the run. Tests:
`internal/engine/apply_test.go` (`TestSettingsChangeKeepsTheDiscordConnection`, `TestClientIDChangeReconnectsToDiscord`,
and `TestSettingsReachWhatReadsThem`, which fails when `internal/artwork`, the watchers or the Discord login read a
setting whose reach does not make them again).

**Clearing** (`clear.go`):
- A status counts as shown from the moment it is sent, also when Discord's answer does not come (it may have been
  applied).
- A clear Discord does not take keeps it "shown", so the next check clears again.
- While nothing plays and Discord is connected, it is cleared again every `reclearEvery` (a minute, quietly).
- A file paused within `endSlack` (3 s) of its end has ended.
- Tests: `internal/engine/stale_test.go` (the fake Discord's `slow` and `failClears`).

**The engine's state** is many fields under `e.mu`, changed by the check, the connect goroutine, the connection watch,
the cover finder and the API. Some are grouped: `mode` (`linkMode`) and `backoff` (`sendBackoff`) are always reset
whole (their zero value); `disc` (`discordConn`, the connection and its attempt; zero is "not connected") is reset
whole only by a change of the Discord settings, and field by field elsewhere (stop, start, a lost connection). `chk`
(`checkState`) is what the check decides on: the player that answered, `prev`, `resend`, the pause clock (`pause`) and
the title recheck (`recheck`); it is reset field by field (start, stop, rest, the idle clear). The timing (`pace`) is
fixed in `New` and read without the lock. The rules that keep them in step:
1. A status is due when the player reports a change (`core.NeedsUpdate`) or when `resend` is set (a new connection, a
   late cover, a send Discord did not take).
2. Only a change by the player restarts the pause limit or brings back a status cleared after a long pause.
3. Every place that takes `e.mu` again after asking Discord checks that its run is still the current one
   (`e.cur == r`) before it books anything; a Discord answer also checks that its connection was not let go for new
   settings meanwhile (`discGen`: outside `disc` and never reset, so an older attempt never matches). A check that
   read settings older than the current ones sends nothing (`cfgGen`): a title hidden a moment ago must not go out.
4. The clear after a long pause is booked when Discord took it, not before.
5. A send Discord did not take waits `retryAfter` (5 s, doubling to a minute) before the next try (`backoff`).
6. The link mode (`mode`: `basic` and `noLinks`) holds for the file it was found out for (`mode.key`).
7. A check in which no player answers while a status is up changes nothing once, and asks again after `missWait` (a
   second).
8. With `streamTitle` "auto", the check asks `capture` whether Discord shares the screen and builds the stream form
   ("always") or the usual one ("off"); a change of that sends the same file again.
9. `e.mu` is taken only in a `locked` block (it lets go by `defer`, also after a panic) or with `defer`. Inside a
   block: field work, pure functions, ending or starting the engine's own goroutines (the watches, the remotes,
   `art.Close`) and taking the stats for the file (`statSnapshot`). Nothing there takes `e.mu` again (it is
   not reentrant: that hangs), logs, calls `OnRest`, or waits for Discord or a player. Log lines are queued
   (`pendingLog`) and written in order as soon as the lock is released. One read under the lock remains: the cover
   finder reads its cache file when it is made (start, and a settings change that reaches the lookups).
10. The check (`tick`) is observe -> decide -> act. `observe` asks the players and works out what their answer means
    (playing, hidden, ended, the screen share), with `e.mu` released. `decideLocked` takes `e.mu` once: it lets an
    answer go whose run ended or whose settings changed meanwhile, calls `decide`, books its answer, and reads what
    `act` needs (the connection, the cover finder, `discGen`). `decide` is a pure function: the check's state
    (`chk`), what it reads from the rest of the engine (`world`) and the observation go in; the step, the next state
    and the lines to log come out. `act` does the step with `e.mu` released (ask again, clear, connect or send) and
    books Discord's answer in short locked sections, under rule 3.

Tests: `internal/engine/decide_test.go` and `state_test.go`. `TestDecide` lists the check's paths through `decide` as
a table, each with the whole state after it and the exact lines. `TestStatusConverges` runs random orders of player,
Discord and settings events against the fakes and checks that Discord ends up showing exactly what the player's last
state calls for. After a change to the check loop, run it with more orders:

    MPRP_CONVERGE_SEEDS=500 go test -count=1 -run TestStatusConverges ./internal/engine

## The stream title
`streamTitle` ("auto", "always", "off"): Discord names a stream after a Playing activity only, so the engine builds the
Playing form while Discord shares the screen ([users' view](how-it-works.md#on-your-streams),
[decision](decisions.md#behaviour)).
- `internal/capture` tells a share from the thread Discord's app runs only then (`shareThreads`: `RsVideoSource`; the
  names and start times of Discord's threads, walked with `NtGetNextThread` and `GetThreadDescription`, about 15 ms a
  look). Seen with Discord 1.0.9267 for a screen share and a window share, not for the share picker or a camera.
- A second sign is Windows' record of screen captures per program
  (`HKCU\...\ConsentStore\graphicsCaptureProgrammatic\NonPackaged`; a stop time of zero means a capture runs). Windows
  11 25H2 and later no longer write it there.
- A watch reports changes of both. Nothing on other systems.
- If Discord renames the thread, "auto" sees nothing: the fix is the name in `shareThreads`, found by listing Discord's
  thread names while a share starts and stops.
- Engine tests never look at this computer (`Options.Sharing`; the engine tests' `init` replaces the default). The
  capture package's own tests read this computer's Discord, read-only. It cannot be tried against a real Discord in
  tests: it is checked on a real stream.

## Updates
[Users' view](troubleshooting.md#updates).
- **When:** as the program starts, then every six hours by the wall clock (`scheduleUpdateChecks`).
- **Window open:** a found version is offered at once by a dialog (`askUpdate` in `ui-update.js`: Update now or Not now, once
  per version; the notice at the top brings it back).
- **Automatic install** (`autoUpdate`, on by default; Windows and Linux; when it applies: `autoEnabled`): at a quiet
  moment (`quietMoment`: nothing shown on Discord, no settings window; never in the first ten seconds after the start
  or after a window was asked for, `settle`). The new copy starts in the tray (`auto-updated` marker in the data
  folder) and says so once.
- **Waits and system calls:** the waits (`settle`, `proofWait`, ...) and the starting and ending of a copy are
  `updateSys` (`cmd/mprp/update.go`; tests give their own).
- **Hand-over** (`handOverTo` in `cmd/mprp/update.go`): the old copy frees the window, tray, port and
  single-instance lock and waits for the new copy's `ipc.json`. If it does not come, it puts the old program file back,
  writes `update-failed` (the version, which is not installed by itself again) and starts itself again with
  `--update-failed`. On the new copy's side, config.json is held (`Store.HoldWrites`) until its `ipc.json` is written:
  the old version, if put back, must be able to read the file.
- **The program file's former name** (`selfrename.go`): an install from before the rename keeps its file name across
  in-app updates (`MPCvibedRPC.exe`, `MPCvibedRPC-linux-amd64`, ...). `followName` gives such a file (exact name; any
  case on Windows) the current release name, at a normal start, or after an update once the hand-over is over
  (`afterHandOver`, with the clean-up of the update's leftovers, `proofWait` + 30 s after the start: the old copy can
  put its own file back until then); never with `--update-failed`, never while an update installs. A different file of
  the new name in the folder leaves both; the same bytes move the former one aside (`<former>.old`, deleted at the next
  start). Then the program's path (`a.exe`, `winsys.SetProgramFile` for the window's relaunch command, since Windows'
  `os.Executable` keeps the old path) and the run-at-login entry that named the old file (`autostart.FollowRename`)
  follow.
- **Red dot:** while an update waits, the tray and menu bar icon show a dot (`assets.IconUpdate`, made by
  `tools/mkico -dot`; macOS: `winsys.menuBarIcon`).

## Adding things

### A new player
1. A reader package with unit tests on recorded-style responses.
2. One row in the engine's `readers` table (`engine/readers.go`) *after* the existing players: when it is asked, how
   the check asks it, its rows in Run a check and its part of the "Looking for a player on ..." log line. Engine tests
   including player order.
3. Its row in `players` (`core/icons.go`): the logo file in `docs/players` (credited in `THIRD-PARTY-NOTICES.md`),
   its site and its Discord application name.
4. Setup support in `playersetup` if the player needs switching on.
5. A live run in `tools/ci/live-players.sh` if it exists on Linux or macOS. A Linux MPRIS player only needs its
   bus-name part in `mpris.videoPlayers`, its process name in `playersetup.unixPlayers`, and the lists below.
6. Every place that lists players: `ui.html` and the page script (`ui*.js`) (welcome card, "No player is answering" card, "Nothing
   playing" hint, Privacy "What else leaves this PC"; the macOS and Linux texts are in `OS_TEXT`), the README (tagline,
   What you get, Getting started, the Players table, Help), `docs/how-it-works.md` (Players in detail),
   `docs/troubleshooting.md`, `docs/development.md` (Where things are), `docs/config.md`, the help texts in
   `store/schema.go` (`port`, `mpris`, `iinaPipe`), `SECURITY.md`, `.github/ISSUE_TEMPLATE/bug_report.yml`, the exe
   description in `tools/mkrsrc/main.go`, the header comment in `main.go`, `diag`, and the repository description and
   topics. `TestPlayersAreNamedEverywhere` catches a missed text.

### A new setting
A field with a `json` tag and a `reach` tag ([settings changes](#the-engine)) in the right group of `core.Config`
(`Settings`, `Accounts` for what a sign-in writes, `Secrets` for its tokens and keys, `Hooks` for catalog addresses)
and its default in `DefaultConfig()` (`TestEverySettingHasAReach`); a `Field` in `store/schema.go` if it belongs in the
window, of one of the kinds `store.Kind` lists (`KindInt` needs Min/Max; `KindSecret` for passwords and keys); a row
in `docs/config.md` with the default in JSON form (`TestEverySettingIsDocumented`); `diag.summarise` if the value is
private (shown as "(set)"). A setting that hides something from the status must hide it in the log and in Copy
diagnostics ("Why this title") too.
A setting of the program itself (the `"app"` block) is a bool or string field of `store.App`, with its default in
`defaultApp` and its row in `docs/config.md`; the field order is the order config.json writes them in.
Defaults that change behaviour for existing users need the maintainer's decision and a line in the release notes.

### A new catalog service
An entry in `core.Sources` with its id and match name constants (id, label, use, host: it gets its switch on the
Privacy tab; `Base`, the address the host filter blocks when it is off and Run a check asks; `Usable` if it needs a
key); a `<Name>Base` field with its default in `core.Config` (tests point it at a fake); its id in the default
`artworkSources` and/or `episodeSources` (a default change needs the maintainer); its code (search, season, pinned
page, episode list, requests, candidates) in its own `artwork/cat_<name>.go`, with its `Catalog` there, listed in the
`catalogs` table (`artwork/catalog.go`, in the order of `core.Sources`: `TestCatalogsMatchSources`): the functions
for what it can do (`Search`, `Season`, `Episodes`; a nil one is a capability it lacks, which every list of catalogs
skips) and the fields that say how its data reads (the comments on the type list them: the ids it gives, anime only,
and so on); if a fix can pin its pages, its address in `core.EntryPage` and its readers in
`pageReaders`; a subtest in `internal/artwork/live_test.go` (the canary); its row in `SECURITY.md`; the credit its terms ask for (Help tab credits, `THIRD-PARTY-NOTICES.md`); and
`docs/config.md`.

### A new outside address
Any host the code names (a service, a link, an image) goes in `core.Hosts` (or `core.Sources`) and in `SECURITY.md` >
Where it connects; `TestEveryHostIsListed` scans the code and the page and fails otherwise.

## Testing
`go test -count=1 ./...` runs nearly everything:
- the parsers, artwork matching and activity builder against the golden data (tens of thousands of cases);
- the engine against fakes: MPC-HC, mpv, VLC, Plex, Stremio, Jellyfin / Emby and Discord;
- the whole program, built and driven end to end (not on Windows: `TestEndToEnd` and `TestEndToEndUpdateRollback`
  skip there, and the Windows smoke test in CI covers them; they run on Linux and macOS, the rollback test on Linux only).

What CI adds (the race detector, the lint gates, the smoke tests, the live jobs and the canary) is in [CI](#ci). How to
run a copy or a real player without touching an installed setup: [Running the program safely](#running-the-program-safely).

**Tests that tie texts to the code** (keep them passing; they fail when a doc falls behind):
- `TestEverySettingIsDocumented` (`internal/store`): every setting has its row and default in [config.md](config.md).
- `TestEverySettingHasAReach` and `TestSettingsReachWhatReadsThem` (`internal/engine`): every setting has a `reach`, and
  the settings the cover finder, the watchers and the Discord login read make them again when they change.
- `TestPlayersAreNamedEverywhere` (`cmd/mprp`): every text that lists the players names them all.
- `TestEveryHostIsListed` and `TestSecurityListsEveryHost` (`internal/core`): every outside address the code and the
  page name is in `core.Hosts` or `core.Sources`, and `SECURITY.md` names each.
- `TestPageScriptParses` (`internal/assets`): `node --check` on the joined script (`assets.JS`; skips without Node.js).
- `TestPageBehaviour` (`internal/assets`): runs the joined script in a small fake DOM with a stubbed `fetch`
  (`testdata/page_test.js`): the saver, the status sync, Text lines and Fix a match; it also runs the shared text-lines
  table (`internal/core/testdata/lines.json`, which `TestExpandFollowsTheSharedTable` runs through the program's own
  code), so the page's sample and the card fill a line alike. Skips without Node.js.
- `TestChangelog` (`cmd/mprp`): the newest changelog entry is the version in `main.go`.
- `tools/relnotes`'s test: the release text renders from `internal/assets/changelog.json`.
- `TestLinksResolve` (`tools/doclinks`): every relative link and `#anchor` in every Markdown file resolves (GitHub's
  anchor rules; links to other websites are not followed).
- `TestWorkflowsFindTheirScripts` (`tools/doclinks`): every script, action and tool folder that `.github/` and `tools/ci` name
  exists (the canary's `paths:` list too), and a script a workflow runs directly keeps its executable bit.

### Writing tests
- `tools/ci/test-noskip.sh` fails CI when a test skips that should run on that OS. A new test that is Linux-only,
  Windows-only or opt-in must be added to the list in that script (`ci.yml` and `release.yml` both use it). The
  live test scripts run it with `--only NAME`, so a live test that skips fails its CI job.
- Engine and `discord` tests use a fake Discord (`pipe/pipetest`: a Unix socket on Linux and macOS, a named pipe on Windows) and the engine tests fake players (`players_test.go`,
  `vlc_test.go`). Wait for state with the `eventually()` helper rather than reading it once.
- The fake web servers (players, Plex, Stremio, Jellyfin, Kodi, catalogs) run on an in-memory network
  (`memnet_test.go`; a test in a bubble has one of its own): start one with `newMemServer(t, h)`, not
  `httptest.NewServer`, and the engine reaches it through the `Options.HTTPClient` that `newTestEngine` sets. Over
  loopback TCP every closed connection holds a port for about two minutes, and a long run (`MPRP_CONVERGE_SEEDS=500`)
  would use up Windows' ports. An address no fake listens on is refused, never dialled for real. Only Kodi's
  notification port and `TestLivePlayer` use loopback TCP; the program itself runs with `Options.HTTPClient` unset,
  which these tests do not cover.
- Engine scenario tests are in package `engine_test`: they drive the engine as the program does and reach inside only
  through `export_test.go` (a few accessors that take the engine's lock). A change to the engine's insides changes
  that file, never a test's checks. Unit tests of single functions (`decide`, `disc`, `fixes`, `folder`, `stream`,
  `safego`) and of the stats file's write order (`stats_test.go`) stay in package `engine`.
- Engine tests run in parallel and poll every 25 ms (`newTestEngine` sets `Options.MinPoll`; `ReclearEvery`,
  `RecheckAfter` and `RetryAfter` shorten the other waits). So a test must never change a package variable; the one
  that has to (it shortens `discord.RequestTimeout`) stays sequential.
- Pure timer logic (`TestNudgesArePaced`) and every engine test whose fakes all live on the in-memory network run on
  `testing/synctest`'s fake clock (`inBubble`, `bubble_test.go`: a network of its own, Discord dialled through
  `discord.Client.Dial`), so their waits take no time and "nothing was sent for N" covers the same checks on every
  machine. A test with subtests has the bubble inside each subtest (`t.Run` cannot be called in one). The tests that
  need the real wire or the real clock (real pipes and sockets, resting, a late answer over a pipe's buffer) are named
  in `bubble_test.go`. A fake must not block on a `sync.Mutex` a test holds: a bubble cannot move its clock past it.
- In `cmd/mprp` the window (X order, minimise to the tray) and the automatic-install tests run in a bubble the same way
  (`inBubble`, `cmd/mprp/bubble_test.go`); the sign-in tests (fake servers on real sockets) and the hand-over tests
  (a real second process) keep the real clock.
- `Options.Pipes` keeps a real local MPC-QT/mpv/IINA out of the tests, and `Options.MPRIS` the real session bus; VLC is
  only asked when a test sets a password. On macOS a socket path may only be 104 bytes, so test sockets go in a short
  folder under /tmp there (`sockDir`).
- Run `go test -race` somewhere that supports it (Linux CI) after concurrency changes.
- **Window script changes need the real page opened** ([how](#running-the-program-safely)): unit tests cover the
  server side, `TestPageScriptParses` only catches a script that does not parse, and `TestPageBehaviour` checks a
  few behaviours in a fake DOM, not the look.

## CI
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
| `plex` | live | `live-plex.sh`: the official Plex Media Server image (unclaimed, no account), a stand-in player reporting through `/:/timeline` |
| `jellyfin` | live | `live-jellyfin.sh jellyfin\|emby`: the official images, the first-run wizard with a made-up user, a stand-in player (`/Sessions/Playing`), the real sign-in (password and Quick Connect) and the live engine test |

"Live" jobs run **once per pull request** (when it is opened, reopened or marked ready), by hand (`workflow_dispatch`)
and in the canary, not on every push ([decision](decisions.md#releases)). The build-and-smoke steps are the composite
actions `.github/actions/build-windows` and `build-unix`, shared with `release.yml`.

Other workflows:
- **`docs.yml`** (every push to a branch other than `master` and every pull request, with no paths filter): runs only
  the tests that read the documentation (`TestEverySettingIsDocumented`, `TestPlayersAreNamedEverywhere`,
  `TestEveryHostIsListed`, `TestSecurityListsEveryHost`, `tools/relnotes`' tests and `tools/doclinks`, which also checks that the workflows find their scripts), because `ci.yml` skips a change
  that touches only documentation.
- **`release.yml`** (on a tag): tests, builds, smoke-tests and publishes; it does not run the lint gates (they gate the
  pull request before the merge). See [maintaining.md](maintaining.md#releasing).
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
  failed jobs once more, without anyone having to, when the runner failed rather than the change: a job that never
  got a machine, or one that failed in a step named `Install ...` (or in checkout, setup-go or an artifact step).
  A failed test, build or gate is not re-run, so a flaky test still shows, nor is a run whose branch has moved on; the
  canary re-runs any failure once. When the second attempt of a `ci` or `docs` run fails only because no job got a
  machine again, a third attempt follows five minutes later.
- **macOS jobs fall back to Intel on a re-run.** `test`, `unix` and `players` start on `macos-latest` (Apple silicon),
  which GitHub has run short of for hours; every re-run of them (by `retry.yml` or by hand) runs on `macos-26-intel`,
  the same macOS from another pool of machines. The app is one program for both (`package-macos.sh`), so a re-run
  tests its Intel half. The job keeps its name (`test (macos-latest)`). IINA mostly does not stay running on those
  Intel machines (it crashes in macOS's window layout): there, its live check is let through with a notice when IINA
  has quit by itself (it still fails when IINA runs and is not found). For the same reason a canary whose macOS job
  failed its own step is reported at once, not re-run: an Intel re-run could not confirm what failed on Apple
  silicon. When GitHub retires its Intel Macs, drop the
  fallback (`runs-on` of those jobs in `ci.yml`).
  `auto-retry.sh` decides (`RUN_ID=<id> WORKFLOW=ci tools/ci/auto-retry.sh` says what it would do for any past run).
  It never re-runs a release run, which publishes.
- **`downloads.yml`** (every three hours, and ten minutes after each release): the project's own download count
  (people downloading the program files, not checksums or notices, without the project's own downloads), written to
  the `stats` branch only; `master` is never written by a workflow. The README's badge shows GitHub's own count ([decision](decisions.md#releases)); the exact one is
  `summary.json` on `stats`. It counts from `baseline.json` (run the workflow by hand with `baseline` ticked to start it again from the counts now) minus the ledger of development downloads
  ([dev-download.sh](maintaining.md#downloading-release-files)). `notCountedYet` in its summary is a recorded download
  GitHub has not counted yet (it lags by minutes); if it stays above 0, a recorded download never happened.

A Go security fix means bumping the patch version in `go.mod` alone: every `setup-go` reads `go-version-file`.

### Rules for CI files
- **Actions are pinned by commit** (`uses: owner/action@<sha> # vX.Y.Z`); Dependabot updates the pins. A new action
  gets the same form, and a job gets only the `permissions` it needs (workflows are read-only by default). The lint
  tools are pinned in `tools/lint/go.mod`, which Dependabot updates too (one grouped pull request).
- **Whatever a job downloads before it tests goes in a step of its own named `Install ...`,** with retries and a time
  limit on each try: Ubuntu packages through `apt-install.sh` (three tries, no man-page index, an interrupted install
  repaired), anything else through `retry.sh TRIES PAUSE timeout SECONDS command` (macOS has no `timeout`; Homebrew
  goes without it), server images pulled ahead (`ci_image` in `lib.sh` names them). Then a download that fails for
  longer than its tries is an install failure, which `retry.yml` runs once more, and not a test failure, which it
  leaves alone. Where each try has a time limit, the step's `timeout-minutes` covers all of them (Homebrew's and
  Chocolatey's tries have none: the step's limit stops them).
- The CI scripts share `tools/ci/lib.sh` (the test video, `wait_socket`, `wait_bus`, `done_file`): a shared script
  must source it. `run-annotated.sh` fails a step whose script did not reach `done_file` when `PASSED_FILE` is set: CI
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

## Not yet tried for real
Everything below has only run against fakes, or not at all. Anyone with the setup can try it and report the result
(then move the line to [What has been tried](how-it-works.md#what-has-been-tried)):
- A **pinned taskbar button** of the settings window: it shows the program's icon and starts the program.
- A viewer seeing "Streaming <title>" with no other Playing program running.
- The **update dialog** in the real settings window, the tray's update notice, and the tray icon's sharpness at 200 %
  display scaling.
- The **update notices on Linux and macOS**: a real desktop's notification service (GNOME, KDE Plasma, dunst), its
  click and how it shows the logo, and the macOS notification centre for the ad-hoc signed app (its permission prompt and click). The D-Bus
  messages are tested against a fake bus; the macOS code is only compiled on CI.
- **Copy diagnostics** in a normal browser window (not the `--app=` window).
- **Start with Windows** after it was switched off in Task Manager's Startup list.
- **An install from before the rename** on a real system: its data folder moved (or copied while a file is held),
  its run-at-login entry carried over (the Windows registry with a start switched off in Task Manager, a macOS
  LaunchAgent, a Linux autostart file), and a second start while a copy of the former version still runs. The program
  file's own rename on a real Linux desktop (its autostart file following it).
- **Set up the player connection** end to end (it writes MPC-HC's registry values).
- **MPC-QT's multi-window mode** with a portable build and the live engine test.
- **mpv on a real Linux desktop.**
- The settings window in **Chrome, Brave or Vivaldi** instead of Edge.
- **Plex sign-out** against plex.tv.
- A **Blu-ray's volume label** read from a real drive. (A real disc was recognised once in a real test.)

## Lessons
Short rules learned on this project.

Testing:
- **Fakes only answer what you thought of.** For a parse or lookup change, compare old and new on the real catalogs
  before release: a `git clone --branch vX` copy of the last release, the same scratch test in both, a diff of the
  outputs. Real titles stay in the scratch file; delete it after (and before any full test run).
- **A hung test run:** if a test panics while it holds a fake's lock, the fake's deferred cleanup waits for that same
  lock and never finishes, so the helper `eventually()` (which polls until a condition holds) waits forever. Kill the
  run and run the new tests one at a time with `-timeout 40s -v` to find the one that panics.
- A property test (one that checks a rule over many generated inputs) often fails first because the rule is stated
  wrongly, not because the code is wrong: check the rule first.
- Check the state a timing stands for, not the timing: wait with `eventually()` until the condition holds, instead of
  reading the fake Discord and the engine one after the other (they are updated at slightly different moments, so the
  second read can be stale).
- One run's memory reading misleads (the garbage collector runs when it likes): compare several runs side by side.
- `filepath.Base` does not split Windows paths (with backslashes) on Linux, so code that reads a player's file path
  must not rely on it when the path came from a Windows player.
- An apostrophe inside a single-quoted JavaScript string in the page script (`ui*.js`) ends the string early and breaks the whole
  settings page (`TestPageScriptParses` catches it).

Code:
- When a delay or grace period is removed (for example the wait before the first update check), grep for what other
  code relied on it: the first poll of the players, a page that is still loading, tests that expect "no update yet".
- A feature that reads an operating-system record (for example the Windows record of which program captures the
  screen) must first check that the record is still written today: look at the newest entry's date.
- Before deciding something cannot be done, look one layer down: Discord does not say which window is being shared,
  but the operating system knew. Ask what the system records about it.
- An asset key the Discord application does not hold is dropped silently. The application's assets are public at
  `https://discord.com/api/v10/oauth2/applications/<id>/assets`: check there before relying on a key.

Catalogs and episodes:
- Check an episode-title bug against a source that gives explicit episode numbers (Wikipedia's episode lists). When
  counting entries in a recorded response, parse the JSON lines; counting them with `grep` miscounts.
- The golden season data (the recorded season lists of the catalogs) pins two rules: the earliest entry wins, and a
  "Part" counts as its number. It also pins that a file name with `[ii part]` (the roman numeral "ii" and "part", as
  anime releases write a season) gets no season mark. New season rules must be narrow additions in `pickSeasonEntry`
  (the function that picks a catalog's season entry), checked against that data.

CI:
- The CI scripts run on macOS, which has bash 3.2: no negative array indexes, and no `${arr[@]}` of an empty array
  under `set -u`. `defaults export <domain> -` (reading an app's settings) succeeds for apps that were never installed,
  so it proves nothing about an install.
- Chocolatey's package for PotPlayer (the live Windows job installs it from there) has a checksum that goes stale
  whenever PotPlayer replaces its installer: CI installs it with `--ignore-checksums`.
- When the live Emby job sets up its test server: Emby ignores files with "sample" in the name (the test videos are called "Example Show"); adding a library only
  checks its folders (run the `RefreshLibrary` task); `/Sessions/Playing` needs a `PlaySessionId`; its logs go to
  `/config/logs`.
- Jellyfin 12 (the server the live job runs) ignores the legacy `X-Emby-*` headers unless `EnableLegacyAuthorization` is on: send
  `Authorization: MediaBrowser ...`.
- To learn a third-party server's API without an account, run its official image on a CI branch with a probe script.

Working practice:
- **Before building a sketched feature, check that it can do something for the user, and say its limits first.** For
  example, Discord's status only goes through the local Discord app, so a "keep following Plex while Discord is
  closed" switch would change nothing on any profile.
- **A narrow test someone sanctioned** ("read-only, no setting changes") stays inside it, and its unavoidable side
  effects (recent-files lists, titles visible to friends on Discord) are named before it starts.
- **Commit after every coherent step.** A power loss once zero-filled the one file that had uncommitted edits; git's
  objects were fine. `git fsck --full` plus a scan for zero-filled text files is the damage check.
- **In a verify-then-commit command chain, never put `;` before the commit**: a failing check must stop it.
- **`git config` run inside a `git worktree` writes the shared `.git/config`** (it once switched the main checkout off
  `autocrlf`). Use `git -c key=value` per command, or a separate clone.
- **Two people or agents on one checkout commit only their own paths** (`git commit -- <path>`), never `git add -A`.
