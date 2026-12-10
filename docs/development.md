# Development

How MPRP is built, tested and kept working.

- Rules for every change: [CONTRIBUTING.md](../CONTRIBUTING.md). AI tools: [AGENTS.md](../AGENTS.md).
- Releasing, CI and screenshots: [maintaining.md](maintaining.md).
- Using the program: the [README](../README.md).

## Glossary

| Term | Meaning |
|---|---|
| check, tick | One round of the engine's loop: ask the players, then update Discord if something changed. Every `pollInterval`, 5 s by default. |
| nudge | A player event (pause, seek, new file) that brings the next check forward. |
| standby | Showing is on, but nothing plays yet, so Discord has not been contacted. |
| resting | Discord and the window are closed: a check only looks whether Discord has started. |
| golden data | Recorded reference outputs in `internal/*/testdata/*.gz`. Frozen: never regenerate them. |
| throwaway copy | The program run with a data folder of its own (`MPRP_HOME`), so it cannot touch an installed copy. |
| smoke test | CI starts the built program on its own system and checks it from outside. |
| live jobs | The jobs of `weekly.yml` that run the engine against real players and servers. |

## Building and running
MPRP is Go, standard library only. Build with the Go version in `go.mod`. Test with `go test -count=1 ./...`.

Windows. The first step adds the icon and version details and is optional:

    go run ./tools/mkrsrc -version X.Y.Z -out cmd/mprp/rsrc_windows_amd64.syso
    go build -trimpath -buildvcs=false -ldflags "-H=windowsgui -s -w -X main.version=X.Y.Z" -o MPRP.exe ./cmd/mprp

Any system can build this with `GOOS=windows`.

Linux:

    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=X.Y.Z" -o MPRP-linux-amd64 ./cmd/mprp

macOS is built on a Mac with cgo by `tools/ci/package-macos.sh VERSION OUTDIR`.

- The menu bar icon and the settings window (WebKit) are in `internal/winsys/macapp_darwin.go`, built only with cgo.
- Without cgo the program still runs, but the settings open in the browser and there is no menu bar icon.

Flags:

| Flag | What it does |
|---|---|
| `--background` | Start in the tray. |
| `--home <folder>` | A data folder of its own, like `MPRP_HOME`. |
| `--after-update` | Set on the copy an update started. |
| `--update-failed` | Set on the old copy that an update put back. |
| `--version` | Print the version and exit. |
| `--serve` | macOS: the copy that keeps running after the app is opened. |

## Running the program safely
Never touch a real setup while testing ([the rule](../CONTRIBUTING.md#ground-rules)). Use throwaway copies and fakes.

- **A throwaway copy.** `MPRP_HOME=<scratch folder>` (or `--home`) gives a copy its own data folder and its own autostart
  name.
- **A quiet config** for it: `{"app":{"openWindow":false,"startPresence":false,"checkUpdates":false,"welcomeSeen":true}}`.
- **Keep `checkUpdates` off.** With it on, a copy without a window installs what its update server offers after ten
  seconds. To try the update dialog, switch it on in the open page: that checks at once.
- **The page** is `http://127.0.0.1:<port>/?t=<token>`. Port and token are in `<MPRP_HOME>/ipc.json`.
- **Showing on Discord.** `api/start` with nothing playing is safe, because Discord is contacted only once something
  plays. To keep a real player from being picked up, point `port` at an unused port and leave `mpvPipe` and `vlcPassword`
  empty.
- **Resting.** A copy rests while Discord and its window are closed. Keep the window open to test players without Discord.
- **Update checks.** Set `MPRP_UPDATE_API=http://127.0.0.1:<port>` and serve three answers, with `tools/ci/fake-http.ps1`
  or a small Go server.
- **Other variables.** `MPRP_BROWSER=none` opens no window. `MPRP_FOREGROUND=1` keeps a macOS copy from handing over to a
  detached one.
- **Portable players.** Use portable builds in a scratch folder and check their published checksums.
  - MPC-QT: `portable.txt`. MPC-BE: an ini next to the exe. mpv: `portable_config\`.
  - VLC: a `portable\` folder next to `vlc.exe`, started with `--no-qt-privacy-ask`.
  - Make test videos with mpv's encoder from `lavfi` sources, with generic names.
  - Afterwards check `%APPDATA%`, `%LOCALAPPDATA%` and `HKCU\Software`.
- **Accounts.** Never sign in to a real one. Every reader has fakes (`internal/plex`, `internal/stremio`,
  `internal/jellyfin` and the tests in `cmd/mprp` and `internal/engine`). A small fake server on 127.0.0.1 can drive the
  window's sign-in.
- **Leave nothing running.** Quit test copies, stop only processes you started, delete scratch tests before a full run.

### Opt-in live tests
These skip unless their variable is set. `weekly.yml` sets them. PotPlayer and Kodi are tried by hand only.

| Test | Variables |
|---|---|
| `TestLivePlayer` (`internal/engine`) | `MPRP_LIVE_PLAYER` (mpv, IINA, VLC, Celluloid, Plex, ...) and `MPRP_LIVE_TITLE`, plus the player's own, written in full: `MPRP_LIVE_PORT`, `MPRP_LIVE_MPV_PIPE`, `MPRP_LIVE_IINA_PIPE`, `MPRP_LIVE_VLC_PORT`, `MPRP_LIVE_VLC_PASSWORD`, `MPRP_LIVE_KODI_ADDRESS`, `MPRP_LIVE_KODI_PASSWORD`, `MPRP_LIVE_PLEX_ADDRESS`, `MPRP_LIVE_PLEX_TOKEN`, `MPRP_LIVE_JELLYFIN_ADDRESS`, `MPRP_LIVE_JELLYFIN_USER`, `MPRP_LIVE_JELLYFIN_PASSWORD` |
| `TestLiveJellyfin` (`internal/jellyfin`) | `MPRP_LIVE_JELLYFIN_ADDRESS`, `MPRP_LIVE_JELLYFIN_USER`, `MPRP_LIVE_JELLYFIN_PASSWORD`, `MPRP_LIVE_JELLYFIN_PRODUCT` (`Jellyfin` or `Emby`), `MPRP_LIVE_TITLE` |
| `TestLiveCatalogs` (`internal/artwork`) | `MPRP_LIVE_CATALOGS=1` |

`MPRP_LIVE_EVENTS` (`pipe`, `kodi` or `mpris`) **changes the player's state**: it pauses the real player, expects the pause
at once, then resumes.

Example: `MPRP_LIVE_PLAYER=mpv MPRP_LIVE_TITLE="Sample Movie" go test -count=1 -run TestLivePlayer -v ./internal/engine`

## Where things are

### The program: `cmd/mprp`
| File | Job |
|---|---|
| `main.go` | the command line, `var version` |
| `app.go` | the `app` type, the start plan, the quit |
| `api.go` | the local API handlers; each reads the page's body into a request type (`decodeBody`) |
| `update.go` | update checks, install and hand-over; the policy is in `internal/updater` |
| `selfcheck.go` | Help > Run a check (its lines never hold a title) |
| `window.go`, `tray.go` | the window's state, the tray and menu bar icon and menu |
| `accounts.go`, `plex.go`, `stremio.go`, `jellyfin.go` | the sign-ins and the shared sign-out |
| `launch_darwin.go`, `launch_other.go` | macOS: started from the Finder, it hands over to a detached `--serve` copy |

A panic ends only what it happened in, with an ERROR line. Background work runs through `engine.Go` and tray actions through
`engine.Safe`.

### Packages: `internal/`
Imports run one way. `core` imports only `jsre`. The readers, `songtags`, `artwork`, `store` and `server` import `core`.
`engine` imports the readers, `songtags`, `artwork` and `discord`. `diag` imports `engine` and `store`. `cmd/mprp` imports all, and
nothing imports it. Each package's comment says more.

| Package | Job |
|---|---|
| `engine` | the check loop: asks the players, builds and sends the status, clears, settings changes without a restart |
| `core` | settings, file-name parsing (`parse.go` the name and numbers, `parse_clean.go` release junk, editions and ads, `parse_episode.go` episode markers), the status itself, privacy rules, the player table (`icons.go`), catalog sources, every outside address (`hosts.go`) |
| `artwork`, `jsre` | cover and episode-title lookups, one `cat_<name>.go` per catalog; `jsre` runs JavaScript-style patterns on Go's `regexp` |
| `store`, `jsonx` | `config.json`, the window's settings fields (`schema.go`), validation; a JSON writer that keeps key order and unknown keys |
| `server`, `assets` | the local API on 127.0.0.1; the embedded page (`ui.html`, `ui.css`, `ui.js`) and `changelog.json` |
| `winsys` | the operating system: tray, window, browser, single instance (see below) |
| `discord`, `pipe` | Discord's local IPC; named pipes on Windows and sockets elsewhere. `pipe/pipetest` is the fake Discord end |
| `mpvipc`, `vlchttp`, `kodi`, `potplayer`, `mpris`, `dbus` | the player readers, all read-only. `mpris` reads only an allowlist of video players |
| `plex`, `stremio`, `jellyfin`, `remote` | the account readers; `remote` is what they share (back-off, sign-in waiting); `remote/remotetest` is a fake server |
| `songtags` | a song file's title, artist and album (ID3v2, Vorbis, MP4); every size checked; `engine/songs.go` asks it once per file |
| `capture` | whether Discord shares the screen (Windows, read-only) |
| `conns` | counts requests by host for the Privacy tab. A new HTTP client must keep the default transport |
| `proc`, `notify` | starting helper processes hidden or detached; Linux update notices over D-Bus |
| `playersetup` | Set up the player connection: the only code that closes other programs and writes their settings |
| `autostart` | Start with Windows, and at login on macOS and Linux: the only code that writes the Run key and login items |
| `diag` | Copy diagnostics: keeps titles and file names, leaves out paths, server names, sign-ins, keys and the Never show list |
| `updater` | release check, download, checksum, swap and restore; the update policy and its markers |
| `logo` | the program's icon, drawn in whole numbers so every system makes the same pixels |

`internal/engine` files, where the name does not say it: `readers.go` is the table of players in the order they are asked,
`decide.go` is the check's pure decision, `send.go` the send and its booking, `remote.go` the account watchers.

`internal/winsys`: `win32_windows.go` holds every Win32 call and the numbers more than one file uses. The taskbar files
(`taskbar_windows.go`, `iconkeeper_windows.go`, `windowicons_windows.go`) give the browser window its name and icon from
outside. The `_other` files are stand-ins.

**One check, start to finish.**
1. `engine.loop` (`tick.go`) calls `tick` every `pollInterval`. `tick` lets the engine rest, then `observe`s.
2. `fetchPlayer` asks the rows of `readers.go` in order. The first player that plays wins, as a `core.Info`.
3. `decide` turns that and the connection into a step, and `act` carries it out.
4. A send goes `sendUpdate`, `buildActivity`, where `core.ParseMedia` reads the file name, `artwork.Lookup` finds the cover
   and `core.BuildActivity` writes the status. `discord.Client.SetActivity` writes it to Discord's pipe.

### System-specific code
1. **Choose by feature.** Code every system runs has one untagged entry point that picks the system once, at its top.
   It stays untagged so that every CI system builds and tests it.
2. **Build constraints** only for code that cannot compile elsewhere (Win32, `Flock`, cgo) or a feature one system has
   (the tray, the Cocoa app). Other systems get stand-ins for the exported entry points.
3. **Stand-ins** are one file per constraint and topic, named `*_other.go`. No `_unix` names: that file builds on Windows.
4. **Every constrained file carries its `//go:build` line**, so `grep -rn '^//go:build'` lists them all.
5. **A package's Win32 procs live in one place** (`win32_windows.go`).

### Tools and docs
| Path | Job |
|---|---|
| `tools/mkrsrc` | exe resources |
| `tools/mkico` | writes the icons from `internal/logo`; a test fails when a committed one is out of date |
| `tools/relnotes` | the release text, rendered from the changelog |
| `tools/doclinks` | only tests: every relative link and anchor in the Markdown files resolves |
| `tools/screenshots` | the README pictures |
| `tools/lint` | a `go.mod` that pins the lint tools CI runs |
| `tools/ci` | the scripts of the [CI workflows](maintaining.md#ci-workflows) |
| `docs/` | user docs, `design/`, `research/`, and `players/`, the player logos |

**Never move, rename or delete a file in `docs/players/`, or rename `master`.** Every install fetches the logos from
`docs/players/<name>.png` on `master` (`PlayerIconBase`). Adding one is fine.

The settings window also links these fixed addresses on `master`: `docs/README.md`, `docs/ai.md`,
`SECURITY.md#where-it-connects`, `THIRD-PARTY-NOTICES.md` and `LICENSE`. Keep those paths and that anchor.

## How players are read
Every player is one row of the **player table** (`core.Players`, `core/icons.go`): name, logo, site, Discord name, systems,
process names and MPRIS parts. `playersetup`, `tools/mkrsrc` and the MPRIS allowlist take their data from it.

`engine.fetchPlayer` asks the rows of `engine/readers.go` in this order. Run a check follows it too.
1. the MPC web interface (`port`; `core.PlayerOf` says MPC-HC, MPC-BE or MPC-QT)
2. MPC-QT's pipe
3. mpv's pipe (`mpvPipe`)
4. macOS: IINA's socket (`iinaPipe`)
5. VLC's web interface (`vlcPort`, only with `vlcPassword`)
6. Linux: MPRIS players on the session bus
7. Windows: PotPlayer's windows
8. Kodi's JSON-RPC (`kodiAddress`, only with `kodiPassword`)
9. Plex, Stremio, then Jellyfin / Emby, each only while signed in

The first player that plays a video wins, then music, then paused, then the first that answers
([users' view](how-it-works.md#players-in-detail)). A new player is asked after the existing ones, so MPC-HC behaves as
before ([decision](decisions.md#behaviour)).

- **Songs** (`core.Info.IsSong`: Kodi, Plex, Jellyfin or Emby plays it as music, or the file ends like music) show as
  "Listening to" with their own tags (`Info.Song`: the player's or server's words, or the file's, read beside the check loop
  in `engine/songs.go`), else the file name. They are never looked up or counted.
- **A path counts only when the player is on this computer.** A Kodi on another device gives no `Info.FullDir`, so nothing it
  names is opened here.
- **MPRIS** reads only the allowlist in `internal/mpris`. Music players and browsers offer MPRIS too and must never show
  as "Watching".
- **MPC-QT's pipe** is only asked, never watched.
- **Pipes on macOS and Linux** are sockets in `os.TempDir()`. A copy started at login on macOS takes TMPDIR from
  `getconf DARWIN_USER_TEMP_DIR`, because launchd sets none.

**Player events** (`engine/events.go`) wake the loop early, but the check still reads what plays. They come from `mpvipc.Watch`
(mpv and IINA), `mpris.Watch` and `kodi.Watch`. Tests set `Options.KodiEvents` and `Options.MPRIS`, so no real Kodi or bus
is reached.

### Plex, Stremio, Jellyfin and Emby
These readers only read. Their package comments say how they sign in and watch. What is easy to get wrong:
- **Several devices at once:** `remote.Rank` puts a video that plays first, then a song, then what is paused, as for the
  players.
- **Plex:** the token goes only to the server that answered `/identity` with the chosen id. A shared server gets its own
  `accessToken`, never the account's.
- **`plexJwt`** (off by default) was only tried against a fake plex.tv. Turn it on by default only after a real sign-in,
  with the maintainer's OK.
- **Stremio** has no "now playing" API. The watcher infers pause and stop from the timing of library updates (`judge`). It
  was built from stremio-core's source and has no live test.
- **Jellyfin / Emby:** the password is passed on once and never kept. Error messages never carry the server's address
  (`jellyfin.Reason`).

### Known quirks
- MPC-QT's web page reports a meaningless `playbackRate`, and reports seeking as state 3, which counts as playing.
- VLC 3 rounds `time` to whole seconds, so position times length is used.
- The default corner icon (MPC's logo) is left out for players outside the MPC family.
- `core.FormerClientID` is the upstream Discord application. Installs that saved it read as `core.DefaultClientID`.

### Set up the player connection
`playersetup.SetUp` switches on what each player needs.
- **MPC-HC, MPC-BE:** the web interface. They are closed and reopened after the user confirms.
- **mpv:** `input-ipc-server` in `mpv.conf`. A name the user set is kept.
- **VLC:** `extraintf=http`, a password and `http-host=127.0.0.1` in `vlcrc`. VLC is closed and reopened only if something
  must change, because it rewrites `vlcrc` on exit.
- **IINA (macOS):** an `input-ipc-server` row through `defaults write`. IINA is not closed.
- **MPC-QT** and the Linux MPRIS players need nothing.

## The engine
**Resting** (`engine.rest`). While Discord's pipe is absent and no settings window is open, a check asks no player and the
account watchers stop. A window opening calls `engine.Wake`. Tests get no resting unless they set `MayRest`.

**Settings changes** (`apply.go`). The run goes on and only what a changed setting reaches is redone, so the status does
not blink and Discord stays connected. Each field of `core.Config` has a `reach` tag:

| Reach | Redone | Settings |
|---|---|---|
| `check` | nothing: the next check reads it | the look, `pollInterval` |
| `lookups` | the cover and title finder is made again | what `internal/artwork` reads, `hideTitle`, `showSongs`, `hideFiles` |
| `players` | the player and account watchers start again | ports, pipes, passwords, `mpris`, sign-ins |
| `discord` | the connection is let go and made again | `clientId` |
| `none` | nothing | names for the window, `plexJwt`, `plexKey` |

`TestSettingsReachWhatReadsThem` fails when something reads a setting whose reach does not make it again.

**Clearing** (`clear.go`).
- A status counts as shown from the moment it is sent, also when Discord's answer does not come.
- A clear Discord does not take keeps it "shown", so the next check clears again.
- While nothing plays, a connected Discord is cleared again every `reclearEvery` (a minute, quietly).
- A file paused within `endSlack` (3 s) of its end has ended.

### The engine's state
It is under `e.mu`, in groups (`chk`, `shown`, `disc`, `work` and others). Each group's type comment in `engine.go` says who
resets it. The rules that keep them in step:

1. A status is due when the player reports a change (`core.NeedsUpdate`) or when `resend` is set.
2. Only a change by the player restarts the pause limit or brings back a status cleared after a long pause.
3. Every place that takes `e.mu` after asking Discord checks that its run is still current (`e.cur == r`) and that the
   connection was not let go meanwhile (`discGen`). A check that read older settings sends nothing (`cfgGen`).
4. The clear after a long pause is booked when Discord took it, not before.
5. A send Discord did not take waits `retryAfter` (5 s, doubling to a minute).
6. The link mode (`mode`) holds for the file it was found out for.
7. A check in which no player answers while a status is up changes nothing once and asks again after `missWait` (1 s).
8. With `streamTitle` "auto", the check asks `capture` whether Discord shares the screen. A change sends the same file again.
9. `e.mu` is taken only in a `locked` block, or with `defer`. Inside it: field work and pure functions. Never inside it:
   taking `e.mu` again (it is not reentrant and hangs), logging, `OnRest`, or waiting for Discord or a player. Log lines are
   queued and written once the lock is released.
10. A check is observe, decide, act. `observe` asks the players with `e.mu` released. `decideLocked` takes `e.mu` once and
    calls `decide`, a pure function. `act` does the step with `e.mu` released and books Discord's answer in short locked
    sections, under rule 3.

`TestStatusConverges` (`internal/engine/state_test.go`) runs random orders of player, Discord and settings events against the
fakes. After a change to the check loop, run it with more orders:

    MPRP_CONVERGE_SEEDS=500 go test -count=1 -run TestStatusConverges ./internal/engine

## The stream title
`streamTitle` ("auto", "always", "off"). Discord names a stream after a Playing activity only, so while Discord shares the
screen the engine builds the Playing form ([users' view](how-it-works.md#on-your-streams),
[decision](decisions.md#behaviour)).
- `internal/capture` spots a share from a thread Discord's app runs only then (`shareThreads`). Seen with Discord 1.0.9267
  for a screen and a window share. Nothing on other systems.
- A second sign is Windows' record of screen captures, which Windows 11 25H2 and later no longer write.
- If Discord renames the thread, "auto" sees nothing. List Discord's thread names while a share starts and stops to find it.
- Tests never look at this computer (`Options.Sharing`). It can only be checked on a real stream.

## Updates
[Users' view](troubleshooting.md#updates). The code is in `cmd/mprp/update.go`; `internal/updater` holds the policy.
- **When:** at start, then every six hours. A found version is offered once per version in the open window.
- **Automatic install** (`autoUpdate`, on by default; Windows and Linux): at a quiet moment (`updater.QuietMoment`), never in
  the first ten seconds. The new copy starts in the tray and says so once.
- **Hand-over** (`handOverTo`). The old copy frees the window, tray, port and lock, and waits for the new copy's `ipc.json`.
  If it does not come, the old copy puts its file back, writes `update-failed` and restarts with `--update-failed`.
  The new copy holds `config.json` until its `ipc.json` is written, so a put-back version can still read it.
- **The former program file name** (`selfrename.go`): an install from before the rename keeps its old file name across updates.
  `followName` gives it the current name at a normal start or after a hand-over, and the program's path and run-at-login
  entry follow.
- `updateSys` holds the waits and the starting and ending of a copy, so tests give their own.

## Adding things

### A new player
Model it on VLC or Kodi (a port and a password). The tests named catch a missed step.
1. **Its reader:** a package `internal/<name>` that asks the player and returns a `core.Info`, with unit tests and typed
   errors for what the user must fix, as `internal/vlchttp` does. A stream's name goes through `core.StreamTitle` (or
   `StreamTail`), because its address may hold a key.
2. **Its settings** ([A new setting](#a-new-setting)):
   - fields in `core.Config` with `reach:"players"` and defaults in `DefaultConfig()`
   - their `Field`s in `store/schema.go` under Players: a player that is set up by the button goes in the "Connection
     details" fold (`KindFold`), one that needs typing gets a heading of its own, as Kodi has; an empty password means
     "don't look for it"
   - rows in `docs/config.md` (`TestEverySettingIsDocumented`)
   - a password or address in `diag.privateKeys` (`TestPrivateKeysCoverEverySignIn`)
3. **Its row in the engine** (`engine/readers.go`), after the existing players.
   - A password-protected network player is `webPlayer{id, on, place, newQuery}.row()`, with its block next to VLC's and
     Kodi's: when it is asked, its part of "Looking for a player on ...", and `query<Name>`, which turns errors into a short
     text for Run a check and a long one for the log.
   - Any other kind is a `reader` row with its own `ask`, `probe` and `place`. A player that tells of changes also gets an
     event source in `engine/events.go`.
   - Add engine tests on a fake in `engine/<name>_test.go`, as `vlc_test.go` does.
4. **Its row in the player table** (`core/icons.go`): a new `core.PlayerID` with name, logo, site, Discord name, systems and
   process names. Add the logo as a square PNG in `docs/players/<name>.png` (`TestPlayerIconsExist`) and credit it in
   `THIRD-PARTY-NOTICES.md`. Name its site's host in `SECURITY.md` ([A new outside address](#a-new-outside-address)).
5. **Setup and live runs:** a setup row in `playersetup` if the player needs switching on, and a live run in
   `tools/ci/live-players.sh` if it exists on Linux or macOS. A Linux player read only through MPRIS needs a table row
   (`MPRISOnly`, its bus-name parts), the same parts in `mpris.videoPlayers` (`TestAllowlistIsTheTable`) and the texts in
   step 6, but no logo.
6. **The texts that name players:**
   - `ui.html` ("No player found") and `ui.js` (`players()`, `OS_TEXT`)
   - `noPlayerHint` in `cmd/mprp/selfcheck.go` (`TestPlayerLines`)
   - the README's Players table, `docs/how-it-works.md` (Players in detail) and the list in this page
   - the Privacy list "What else leaves this PC" in `ui.js`, if it can reach another device
   - the help texts of `port`, `mpris` and `iinaPipe` in `store/schema.go`, if it shares them

   `TestPlayersAreNamedEverywhere` checks the table against the README, Players in detail and the page script.
7. **At release:** its line in `internal/assets/changelog.json`, and the repository description and topics.

### A new setting
Tests guard steps 1 and 3 only; check the others yourself. The reach table is under [The engine](#the-engine).
1. A field with `json` and `reach` tags in the right group of `core.Config` (`Settings`; `Accounts` for what a sign-in writes;
   `Secrets` for tokens and keys; `Hooks` for catalog addresses), and its default in `DefaultConfig()`
   (`TestEverySettingHasAReach`).
2. A `Field` in `store/schema.go` if it belongs in the window. Pick a `store.Kind`: `KindInt` needs Min and Max, `KindSecret`
   is for passwords and keys.
3. A row in `docs/config.md` with the default in JSON form (`TestEverySettingIsDocumented`).
4. `diag.summarise` if the value is private, shown as "(set)".
5. A setting that hides something from the status must hide it from the log and Copy diagnostics too: `readAs` in
   `engine/why.go` and `explainDetails` in `artwork/why.go`.
6. A setting that turns something off also stops the work that only serves it. With episode titles off, the lookup is
   skipped (`Resolver.Find`, `wantEp`, `noEpTitle`).
7. A setting that adds something to the status is also turned off in `HiddenActivity` (`core/privacy.go`).
8. A setting of the program itself (the `"app"` block) is a field of `store.App`, with a default in `defaultApp` and a row in
   `docs/config.md`. The field order is the order `config.json` writes. The program changes one through `Store.ChangeApp`.
9. A default that changes behaviour for existing users needs the maintainer's decision and a line in the release notes.

### A new catalog service
1. An entry in `core.Sources` with id and match-name constants. It gets its switch on the Privacy tab. `Base` is the address
   the host filter blocks when it is off and Run a check asks. `Usable` is for services that need a key.
2. A `<Name>Base` field with its default in `core.Config`. Tests point it at a fake.
3. Its id in the default `artworkSources` and/or `episodeSources`. A default change needs the maintainer.
4. Its code in `artwork/cat_<name>.go`, with its `Catalog` listed in the `catalogs` table (`artwork/catalog.go`), in the order
   of `core.Sources` (`TestCatalogsMatchSources`). A nil function is a capability it lacks.
5. If a fix can pin its pages: its address in `core.EntryPage` and its readers in `pageReaders`.
6. A subtest in `internal/artwork/live_test.go`, its row in `SECURITY.md`, the credit its terms ask for (Help tab,
   `THIRD-PARTY-NOTICES.md`), and `docs/config.md`.

### A new outside address
Any host the code names (a service, a link, an image) goes in `core.Hosts` or `core.Sources` and in `SECURITY.md` > Where it
connects. `TestEveryHostIsListed` scans the code and the page and fails otherwise.

## Testing
`go test -count=1 ./...` runs nearly everything: the parsers and status builder against the golden data, the engine against
fakes, and the whole program built and driven end to end (`TestEndToEnd` and `TestEndToEndUpdateRollback` skip on Windows,
where the CI smoke test covers them). What CI adds is under [CI](#ci).

**Tests that tie texts to the code** fail when a doc falls behind. Keep them passing.
- `TestEverySettingIsDocumented` (`internal/store`): every setting has its row in [config.md](config.md).
- `TestEverySettingHasAReach` and `TestSettingsReachWhatReadsThem` (`internal/engine`): see Settings changes.
- `TestPlayersAreNamedEverywhere` (`internal/core`): the README's table, `how-it-works.md` and the page script name every player.
- `TestEveryHostIsListed` and `TestSecurityListsEveryHost` (`internal/core`): `SECURITY.md` names every outside address.
- `TestPageScriptParses` and `TestPageBehaviour` (`internal/assets`): run the page script with Node.js, and skip without it.
- `TestPageBodiesDecode` (`cmd/mprp`): the request types' json tags are the keys the page sends.
- `TestChangelog` (`cmd/mprp`): the newest changelog entry is the version in `main.go`.
- `TestLinksResolve` (`tools/doclinks`): every relative link and `#anchor` in the Markdown files resolves.

### Structuring code
Keep together what changes together. Split a file only when it holds two things a reader looks for by name. Pass one struct
instead of many positional values.

### Writing tests
- A test that skips counts as passed. Live tests go through `live_test` (`tools/ci/lib.sh`), which fails when the test skips.
- Engine and `discord` tests use a fake Discord (`pipe/pipetest`) and fake players. Wait with `eventually()`, never read
  state once.
- Fake web servers run on an in-memory network: use `newMemServer(t, h)`, not `httptest.NewServer`. Loopback TCP holds a
  port for two minutes per closed connection, which exhausts Windows' ports in a long run.
- Engine scenario tests are in package `engine_test` and reach inside only through `export_test.go`.
- Engine tests run in parallel, so a test must never change a package variable.
- A test whose fakes are all in memory runs on `testing/synctest`'s fake clock (`inBubble`, `bubble_test.go`), so waits take no
  time. A fake must not block on a `sync.Mutex` a test holds.
- `Options.Pipes` and `Options.MPRIS` keep real local players and the session bus out of tests.
- A macOS socket path may be 104 bytes: tests that listen on one use a short folder (`os.MkdirTemp("/tmp", ...)`).
- A change to the page script needs the real page opened ([how](#running-the-program-safely)). The tests catch a script that
  does not parse and a few behaviours, not the look.

## CI
A pull request runs `ci.yml`: tests and the real program on Linux and Windows, and the lint checks. `weekly.yml` adds macOS,
real players and real servers, on Mondays and by hand.

**A change that touches macOS code or how a player is read** is not proven by the pull request's run. Start `weekly.yml` on
the branch (Actions > weekly > Run workflow) and read its logs. More: [maintaining.md > CI workflows](maintaining.md#ci-workflows).

## Lessons
Learned on this project.

Testing:
- **Fakes only answer what you thought of.** For a parse or lookup change, compare old and new on the real catalogs: clone
  the last release, run the same scratch test in both, diff the outputs. Delete the scratch file before a full test run.
- **A hung test run:** a test that panics holding a fake's lock makes `eventually()` wait forever. Kill the run and run the
  new tests one at a time with `-timeout 40s -v`.
- A failing property test is often a wrongly stated rule, not wrong code.
- `filepath.Base` does not split Windows paths on Linux.
- An apostrophe inside a single-quoted string in `ui*.js` breaks the whole page (`TestPageScriptParses` catches it).

Code:
- When you remove a delay, grep for what relied on it: the first poll, a page still loading, tests that expect "no update yet".
- Before building on an operating-system record, check that it is still written: look at the newest entry's date.
- Before deciding something cannot be done, look one layer down. Discord does not say which window is shared, but the
  operating system knew.
- An asset key the Discord application does not hold is dropped silently. The assets are public at
  `https://discord.com/api/v10/oauth2/applications/<id>/assets`.
- Check an episode-title bug against a source with explicit episode numbers (Wikipedia's lists). The golden season data pins
  that the earliest entry wins and that a "Part" counts as its number. New season rules are narrow additions in
  `pickSeasonEntry`, checked against it.

Working practice:
- **Before building a sketched feature, check that it can do something for the user.** A "keep following Plex while Discord
  is closed" switch would change nothing, because the status only goes through the Discord app.
- A narrow test someone sanctioned stays inside it, and its side effects are named before it starts.
- **Commit after every coherent step.** A power loss once zero-filled the one file with uncommitted edits.
- In a verify-then-commit chain, never put `;` before the commit.
- `git config` inside a worktree writes the shared `.git/config`. Use `git -c key=value`.
- Two agents on one checkout commit only their own paths (`git commit -- <path>`), never `git add -A`.
