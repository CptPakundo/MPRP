# Roadmap

Where MPRP is heading, what it leaves out, and the outside changes it has to watch. Last reviewed 2026-11-25.

- A change that moves a goal or settles a decision updates this page in the same pull request.
- Re-check the watch list with each Go release, in February and August.

## Principles
- **One job, done well:** show what you watch on Discord, accurately and nicely.
- **Tiny and self-contained:** one file, standard library only, nothing to install, no server to run.
- **Private by design:** no telemetry, no account of its own, no image uploads, counts-only stats, every online service
  switchable off.
- **Honest:** made openly with AI, and exact about what was tested for real.
- **It acts by itself in the right situation,** instead of being a switch someone must remember (the stream title and
  resting: [decisions](decisions.md#behaviour)).
- **Windows first:** MPC-HC's behaviour never changes; macOS and Linux follow without costing Windows anything.

## Next up
Work anyone can take without a decision. Work that waits on one is under [Open decisions](#open-decisions-the-maintainers).
Work in progress is a branch and pull request ([CONTRIBUTING](../CONTRIBUTING.md#picking-up-work)).
1. **The settings window in Chrome, Brave or Vivaldi** instead of Edge: does the taskbar identity (name, pin, icon) apply?
2. **MPC-QT's multi-window mode,** with a portable build and the live engine test.
3. **The stream title on Linux:** find a way to tell that Discord shares the screen (PipeWire, the screen-cast portal).
   Today Linux chooses always or never ([decision](decisions.md#behaviour)).
4. **File names still read wrong:** `Sample.Movie.2014.mkv` (the year stays in the title),
   `Sample.Movie.Special.Edition.1986` (an edition not in the word list), a title that is only a number, `[Group] Sample Show [05][1080p]` (no episode) and
   `Sample Show/2nd Season/05.mkv` (the show is lost).
5. **Drop the former file names from releases (from 2027-06-01).** Delete the `file` lines of `tools/ci/former-names.txt`,
   the two `release.yml` steps that read them and what `verify-release.ps1` reads from them. A copy from before the
   rename (read in the code of v0.9.58, not run) then finds no file of its name in the release: its window says
   "That release has no program file attached." and offers the release page, and it installs nothing by itself. When
   GitHub's API cannot be reached, it tries the old address and says the checksum file could not be fetched (HTTP 404).
   The code that carries settings, autostart and the program file's own name over to the new name stays, so a person
   who downloads the new version by hand keeps their settings.

## Goals

### 1. Keep working when nobody is looking
Outside services and players change without notice. Done when no outside change goes unnoticed for more than a week.
- *Status:* done. `weekly.yml` runs the live tests against the latest releases, one known title per catalog and the Go
  vulnerability check. PotPlayer and Kodi are not part of it.

### 2. Own the foundations
- **Discord application:** *done in 0.9.60.* The default is the project's own, MPRP, and installs that saved the upstream one use it too.
- **Go toolchain:** move to the newest Go every February and August. The supported systems follow Go's (Go 1.27 needs macOS 13).
- **Plex sign-in:** Plex is moving to 7-day tokens. Old tokens still work and no end date is announced.
  - *Status:* prepared. `plexJwt` (off by default) is tested only against a fake plex.tv.
  - *Left:* a real sign-in, which needs the maintainer's OK, then on by default.

### 3. Updates you can trust without a personal signature
The updater checks a checksum from the same release, so anyone able to publish a release could ship to every install.
- *Status:* done except the signed manifest: pinned CI actions, read-only workflows, a byte-for-byte rebuild from the tag
  (`tools/ci/reproduce.sh`) and immutable releases.
- *Left:* a manifest signed with an offline Ed25519 key whose public half is built in. It needs the maintainer's key.
- *Not planned:* checking GitHub's build attestations inside the program. They stay available to check by hand.

### 4. Private by design, and provably so
- **One list of every host the program may contact,** with a test that fails on any other. *Done:* `core.Hosts`,
  `core.Sources`, SECURITY.md and `TestEveryHostIsListed`.
- **A "recent connections" view:** host, count and time, never titles. *Done:* Privacy tab, in memory only.
- **MPC-HC's web interface answers any web page once switched on,** with no password. The Privacy tab and SECURITY.md say so.
- **Sign-ins out of plain text in `config.json`.** *Done on Windows* (DPAPI, 2026-11-25). macOS and Linux stay plain, and
  the system key store is not planned.

### 5. Readable by a human, decisions in the open
- **A public record of decisions and non-goals,** each with its reason. *Done:* `docs/decisions.md` and below.
- **A short note on how AI was used.** *Done:* `docs/ai.md`.
- **No dependencies; keep together what changes together.** *Done:* staticcheck runs on every change, and the four longest
  functions are split into named steps.

### 6. Depth in the core, not breadth
- **Sturdier catalogs, without losing coverage** (the maintainer's intent, 2026-10-18). Never drop a catalog that finds titles
  the others miss. *Status:* specials (S00E01) take their names from Cinemeta's season 0, and specials named in words
  ("Special 02", "OVA 2") are found as the show's season 0.
- **"Why this title?" in Copy diagnostics.** *Done.*
- **A title-language choice for anime.** *Done* for AniList (`animeTitles`).
- **Player events,** so pause and seek show at once. *Done* for mpv, IINA, Kodi and MPRIS.
- **macOS stays best effort:** the maintainer has no Mac, so CI and testers are the test bed.
- **Later, if asked for:** a native Windows ARM64 build, translatable window texts, a Linux tray icon.

## Not goals
Each of these sank or burdened a similar tool, or breaks a principle.
- Uploading or hosting cover images: image hosts break and see private libraries.
- Accounts, telemetry, licence servers, funding pop-ups.
- Signing in to Discord alternatives with users' login tokens. Only the local Discord connection is used.
- A browser extension or streaming websites.
- Reading window titles, OCR, or detecting any app by default. A Windows media-session reader only as an opt-in with an
  allowlist, if ever.
- Built-in scrobbling (Trakt, Simkl, AniList). At most a local event hook that other tools can read.
- Watch-together features, which need servers, and a stored history of titles.
- A Microsoft Store edition, whose sandbox breaks the MPC-HC setup and self-update. Flathub too, whose manifests must not be
  AI-written and whose sandbox is a problem. Both unless real demand appears.

## Considered and left
Weighed and not done, so nobody has to weigh them again.
- **A `.gitattributes` for line ends.** `eol=lf` changes every Windows working copy at once, and `* text=auto` gave CI's
  Windows build a CRLF checkout that broke the reproducible exe (tried once, reverted).
- **Pinning the live tests' images and player versions.** Pins need upkeep, and the weekly run exists to meet the newest versions.
- **Building with `-tags nethttpomithttp2`.** It saves 0.6 MB and is not worth the divergence.
- **UPX compression.** Antivirus programs flag compressed executables.
- **Fetching episode lists less often than every 10 minutes.** That is the cache's life, and a longer one delays a new
  episode's title.
- **MPRIS keeping its bus connection.** A kept connection adds states only CI could test.
- **Stremio's 403 during a sign-in.** What the real service answers is unknown without a real account.
- **Ending the window's browser politely** instead of with `TerminateProcess`. A polite close makes Quit slower.
- **On macOS, the menu bar app wakes four times a second and a logout skips the clean shutdown.** Both are cgo code only CI can test.
- **An episode number in the basic fallback status.** The golden data pins it without one.

## Open decisions (the maintainer's)
1. Keep an offline signing key and sign each stable release. It is one manual step each time.
2. Turn `plexJwt` on by default. It needs one real Plex sign-in first (goal 2), and the maintainer has no Plex account.

Settled: the macOS minimum is 13, and the default Discord application is the project's own (2026-11-25;
[decision](decisions.md#behaviour)). Also settled that day: the Fix a match redesign, text-line templates, the notice after an
automatic update (on by default) and how sign-ins are stored (goal 4). A popup for a found update with no window is not needed
([decision](decisions.md#the-window-and-the-tray)).

## Watch list
Outside facts the program depends on. Rows are as checked on 2026-10-17 unless they say another date.

| Topic | State | What would change things |
|---|---|---|
| Discord local presence | Documented and supported without sign-in (changelog 2026-04-03; Android since 2026-07-28). Settings group "Activity" renamed "Games & Apps" (2026-08-04). No later Rich Presence change (checked 2026-11-11). | Signed-in-only presence, or limits on Watching or the activity name for non-games. |
| Discord stream labels | A share is named after the streamer's first *Playing* activity, never Watching, and a profile shows one card per application, Playing first (checked 2026-11-21; [decision](decisions.md#behaviour)). The program spots a share by the thread `RsVideoSource` (Discord 1.0.9267, checked 2026-11-11). Windows 11 25H2 and later no longer write the capture record. `SCREENSHARE_STATE_UPDATE` needs `rpc.screenshare.read`, which only approved applications get. [Research](research/discord-rich-presence.md). | Discord naming streams after Watching too (the setting could go), opening the share event to local programs, renaming that thread (Help > Run a check shows it), or a way to tell on macOS and Linux. |
| Go and operating systems | Go 1.27 needs macOS 13; Windows 10 stays supported. Discord dropped macOS 11 and 12 in 2026. Go 1.27.3 distrusts some CA intermediates (GO-2026-6809). Go 1.27.4 fixes a crash of HTTP servers that limit request size, as the settings page's does (GO-2026-6859). The builds use Go 1.27.5 (`go.mod`). | Each Go release's notes (February, August), and govulncheck on CI between them. |
| Plex | New short-lived tokens since 2025-09; old ones still accepted. "Plex2Shell" (CVE-2026-96652, -96654, -96655, -96656): Plex Media Server 1.43.2 and older can be taken over without a sign-in and give away the owner's token; fixed in 1.43.3.10861, exploited since 2026-10-17 (checked 2026-10-22). Not a breach of plex.tv. The program sends a server a token only after it has shown its identity, and never the account's token to a shared server. | A retirement date for old tokens; a breach of plex.tv. |
| Jellyfin, Emby | Jellyfin 12 removed the old headers and routes; only endpoints in its OpenAPI spec are kept between majors. 12.0 came out 2026-09-07, 12.4 on 2026-10-26 (checked 2026-11-11). | A new Jellyfin major; Emby API changes. |
| Stremio | Saves playback every 180 s in newer apps, 90 s in older ones; both handled. | Another change to `PUSH_TO_LIBRARY_EVERY`. |
| Catalog services | The public Jikan API (MyAnimeList) closed 2026-10-01 and the program no longer has it. IMDb's suggestion endpoint is unofficial. Wikimedia and AniList rate-limit. TMDB and TVmaze require credit (given). TVmaze's search took 30 to 55 s for an uncached query (2026-10-17), so the program waits in the background. Bulbapedia refused GitHub's runners (403), so the weekly run cannot check it. | A service failing the weekly check (goal 1). |
| Players | VLC 4 unreleased; Kodi 22 in release candidates (RC2, 2026-11-10); IINA 1.5 has a new settings window (1.5.1, 2026-11-06). Newest seen 2026-11-11: MPC-HC 2.8.5, MPC-BE 1.9.3, mpv 0.42.0, MPC-QT 26.07. | New majors of any supported player. |
| Discord alternatives | Fluxer, Stoat and Matrix have no presence API for local apps. Vesktop and similar clients offer Discord's local connection. | An official presence API elsewhere that needs no sign-in. |

## Sources
- Discord: [developer changelog](https://docs.discord.com/developers/change-log),
  [Rich Presence without sign-in](https://docs.discord.com/developers/discord-social-sdk/development-guides/setting-rich-presence),
  [patch notes 2026-08-04](https://discord.com/blog/discord-patch-notes-august-4-2026),
  [macOS 12 support](https://support.discord.com/hc/da/articles/42846930613783--Known-Issue-Support-for-macOS-12)
- Go: [release history](https://go.dev/doc/devel/release), [Go 1.27 notes](https://go.dev/doc/go1.27),
  [vulnerability list](https://pkg.go.dev/vuln/list)
- Services: [Jikan closing](https://github.com/jikan-me/jikan-rest/issues/613),
  [Stremio 180 s](https://github.com/Stremio/stremio-core/pull/1079),
  [Plex JWT](https://forums.plex.tv/t/jwt-authentication/931646),
  [Jellyfin 12](https://github.com/jellyfin/jellyfin/releases/tag/v12.0),
  [TMDB attribution](https://developer.themoviedb.org/docs/faq),
  [MPC-HC web server note](https://github.com/clsid2/mpc-hc/pull/4053)
- Distribution: [GitHub immutable releases](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases),
  [Flathub requirements](https://docs.flathub.org/docs/for-app-authors/requirements)
