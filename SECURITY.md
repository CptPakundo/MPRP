# Security

This program has not had a security audit. Treat it accordingly.

It runs on your computer and talks to Discord and to your player (see [Players](README.md#-players)). On Linux it also
uses D-Bus. Once you set Kodi's password, it talks to Kodi's web server at the address you enter (this computer by
default), and to port 9090 there for notifications.

Every other address is in the lists below. A test fails when the code names one that is missing.
**Privacy > Recent connections** shows which of them the program asked since it started.

## Where it connects

**Asked by the program.** The catalogs. Each has its own switch on the **Privacy** tab.

| Address | Service | When |
|---|---|---|
| `api.themoviedb.org` | TMDB | Only with your own TMDB key. |
| `v3.sg.media-imdb.com` | IMDb | Title search. |
| `v3-cinemeta.strem.io` | Cinemeta | Titles, genres, ratings and runtimes. |
| `api.tvmaze.com` | TVmaze | TV shows, seasons and episode names. |
| `graphql.anilist.co` | AniList | Anime titles and covers. |
| `kitsu.io` | Kitsu | Anime titles, covers and episode names. |
| `wikipedia.org` | Wikipedia | A last-resort cover, from the article's language site (such as en.wikipedia.org). |
| `bulbapedia.bulbagarden.net` | Bulbapedia | Episode names for files named with a production code. |

**Asked only for the job named.**

| Address | Service | When |
|---|---|---|
| `api.github.com` | GitHub | Checking for updates is on (**General > Updates**), or you press **Check now**. |
| `github.com` | GitHub | The same: the release page when the API's hourly limit is used up, and the download. |
| `release-assets.githubusercontent.com` | GitHub | An update is installed: GitHub sends the download from here. |
| `plex.tv` | Plex | Signing in and out, and while signed in (your servers). |
| `clients.plex.tv` | Plex | While signed in: your servers and their addresses. |
| `link.stremio.com` | Stremio | Signing in (the link code). |
| `api.strem.io` | Stremio | While signed in: your library every 20 seconds, and signing out. |
| `letterboxd.com` | Letterboxd | Only with **Look > Link to Letterboxd when it has the title** (off by default). Asks once per title, by its IMDb or TMDB id, whether Letterboxd has a page for it. |

Once signed in, it also talks to your own Plex server, and to the Jellyfin or Emby server whose address you entered
(Players tab). It does so to sign in, to read its session list and to sign out.

**Loaded by the window and by Discord**, not by the program:
- The cover on your status and in the preview comes from the image host the catalog named for it (`image.tmdb.org` for TMDB).
- The player's logo comes from this repository, on `raw.githubusercontent.com`.

**Only linked.** These open in your browser or show as a button on your status.

| What | Addresses |
|---|---|
| Approving a sign-in | `app.plex.tv` (Plex), `stremio.com` (the Stremio link code) |
| The title's page | `www.imdb.com`, `www.themoviedb.org`, `www.tvmaze.com`, `kitsu.io` or the catalog that found it; `letterboxd.com` with Link to Letterboxd |
| The player's site, from its logo on your status | `github.com` (the MPC players), `mpv.io`, `www.videolan.org`, `iina.io`, `kodi.tv`, `www.smplayer.info`, `www.plex.tv`, `www.stremio.com`, `jellyfin.org`, `emby.media` |

## What is kept, and what to know

**Sign-ins.** The Plex, Stremio, Jellyfin and Emby sign-ins are kept in `config.json`.
- On Windows they are encrypted with Windows' per-user encryption (DPAPI). Only your user account on this computer can
  read them. A copied or backed-up `config.json` holds no usable sign-in: elsewhere they count as signed out.
- On macOS and Linux they are plain text.
- A password you type goes to your own server once and is never stored.
- Kodi's and VLC's passwords and a TMDB key are plain text in `config.json` on every system.

**Plex.** Your sign-in goes only to plex.tv and to a server that has first shown, without it, that it is the server you
chose. A server shared with you gets the key plex.tv made for it, never your account's.

**Songs.** The program opens the song files you play on this computer to read their title, artist and album. For
Plex, Jellyfin and Emby they come from the server, for what you play on any of your devices. They go into your status on
Discord and into the log on this computer. With **Privacy > Show songs** off, no song is opened or shown.

**Log.** `mprp.log` and `mprp.log.old` name what was shown on Discord and when, up to about 2 MB. They stay on this computer;
delete them in the settings folder if you don't want that list. What you hide (the Never show list, a hidden title) is not named in it.

**Cover cache.** `artwork-cache.json` holds the answers for titles played in the last 90 days, at most 2000.
**Privacy > Clear cover cache** empties it.

**The settings window** is a page the program serves on this computer only (127.0.0.1).
- Its API needs a key made at every start, and answers no other website (a Host check, and no cross-origin permission).
- The browser is started with a code that works once, for two minutes at most. The key itself never appears on a command
  line that other users of the computer could read.
- A settings file that cannot be read is never overwritten. A new one is written to disk before it replaces the old.

**Streams.** To show the title on a stream only while one is on, the program reads two things on Windows. It never
writes them, and sends nothing of either anywhere.
- The names and start times of the Discord app's threads (not its memory).
- Discord's entry in Windows' record of which program is capturing the screen.

**MPC-HC's web interface** has no password and lets any web page read it (it answers every origin).
- While it is on, a website open in your browser could see what you play and send the player commands.
- **Set up the player connection** limits it to this computer. That keeps other devices out, but not web pages you open here.
- Switch it off in MPC-HC (**Options > Player > Web Interface**) when you stop using this program.
- The missing password is MPC-HC's own design.

## Reporting a problem

Report a security problem **privately**, through
[GitHub's private vulnerability reporting](https://github.com/CptPakundo/MPRP/security/advisories/new), not in a public
issue. There is no guaranteed response time or fix, but reports are read.

## How updates are checked

An update is installed only when the download matches the `.sha256` file published in the same release.

That is not a signature and not the build record described below. The program verifies neither. So whoever can publish
a release in the repository it updates from decides what installs. So does a user who points `updateRepo` (in
`config.json`) at another repository.

A signed release manifest is an open decision in the
[roadmap](docs/roadmap.md#3-updates-you-can-trust-without-a-personal-signature).

## Checking a download

Release files come with a SHA-256 checksum and a signed build record from GitHub. To check that a downloaded
`MPRP.exe` (or `MPRP-macos.zip`, `MPRP-linux-amd64`, ...) was built from this repository by its release workflow:

```
gh attestation verify MPRP.exe --repo CptPakundo/MPRP --signer-workflow CptPakundo/MPRP/.github/workflows/release.yml
```

You can also rebuild `MPRP.exe` and the Linux programs and compare. Every release is published only after a second
runner rebuilt them from the tag, byte for byte.
1. Check out the tag with the files as committed (LF line endings, for example `git clone -c core.autocrlf=false`).
2. Install the Go version named in `go.mod` (the `go` line).
3. Run `tools/ci/reproduce.sh X.Y.Z out`.
4. Compare the files' SHA-256 with the release's `.sha256` files.

The macOS app is built with Apple's tools and cannot be rebuilt this way.

The program itself is not code-signed, so Windows SmartScreen may warn about it. The macOS app has only an ad-hoc
signature (no Apple Developer ID, not notarized), so macOS asks you to confirm its first start.
