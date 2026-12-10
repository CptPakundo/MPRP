# All settings

Every setting, with its default, grouped by the settings window's tabs. The window saves them as you change them.

Settings marked *(config.json only)* are not in the window. Edit `config.json`:
- Windows: `%LOCALAPPDATA%\MPRP\config.json`
- macOS: `~/Library/Application Support/MPRP/config.json`
- Linux: `$XDG_DATA_HOME/MPRP/config.json`, else `~/.local/share/MPRP/config.json`

It is JSON. Write values as the Default column does: `{"artworkSources": ["imdb", "tvmaze"]}`. Settings of the General
tab go inside `"app"`: `{"app": {"checkUpdates": false}}`. Anything missing falls back to its default.

Other pages are in the [docs index](README.md).

## General

These live under `"app"` in `config.json`.

| Setting | Default | What it does |
|---|---|---|
| `autoStart` | `false` | **Start with Windows** (macOS and Linux: at login). |
| `openWindow` | `true` | **Show this window when I open the app.** Off: start in the tray or background. |
| `minimizeToTray` | `true` | **Minimize to the tray** (Windows). Off: minimize to the taskbar. |
| `startPresence` | `true` | **Show on Discord when the app opens.** |
| `checkUpdates` | `true` | **Check for updates automatically** ([how](troubleshooting.md#updates)). |
| `autoUpdate` | `true` | **Install updates automatically** (Windows and Linux). |
| `updateRepo` | `"CptPakundo/MPRP"` | *(config.json only)* The GitHub repository (`owner/repo`) that publishes releases. |

An update is installed only when its release has a `.sha256` file for the download. Otherwise the window links to the
release page.

## Players

| Setting | Default | What it does |
|---|---|---|
| `port` | `13579` | Web interface port of MPC-HC, MPC-BE and MPC-QT. |
| `mpvPipe` | `"mpvsocket"` | The `input-ipc-server` name of mpv. Empty: don't look for mpv ([names](#pipe-names)). |
| `vlcPassword` | `""` | Password of VLC's web interface. Empty: don't look for VLC. Plain text. |
| `vlcPort` | `8080` | Port of VLC's web interface. |
| `kodiAddress` | `"127.0.0.1:8080"` | Kodi's web server, `host:port` or a full `http://` address. |
| `kodiUser` | `"kodi"` | The user name set in Kodi. |
| `kodiPassword` | `""` | The password set in Kodi. Empty: don't look for Kodi. Plain text. |
| `iinaPipe` | `"iina-mpvsocket"` | macOS: the socket in IINA's mpv options. Empty: don't look for IINA. |
| `mpris` | `true` | Linux: **Find video players through MPRIS**. |
| `plexAddress` | `""` | A fixed address for your Plex server, such as `"http://192.168.1.20:32400"`. |
| `jellyfinAddress` | `""` | Your Jellyfin or Emby server, such as `"http://192.168.1.20:8096"`. Set by the sign-in. |

The sign-ins write more values: see [Written by the program](#written-by-the-program).

### Pipe names
A name such as `mpvsocket` is the pipe `\\.\pipe\mpvsocket` on Windows, and a socket of that name in the temporary
folder on macOS and Linux. A full path or `~/...` is used as it is.

How each player is read: [Players in detail](how-it-works.md#players-in-detail).

## Look

| Setting | Default | What it does |
|---|---|---|
| `activityType` | `"watching"` | **Style:** `"watching"` (progress bar) or `"playing"` (timer). |
| `titleAsName` | `true` | **Show the title as the activity name**, not "Watching MPRP". |
| `streamTitle` | `"auto"` | **Show the title on my streams:** `"auto"`, `"always"` or `"off"` ([details](#streamtitle)). |
| `textProgressBar` | `true` | **Text progress bar while paused or streaming.** |
| `progressWidth` | `12` | *(config.json only)* Width of that bar (0 to 40). |
| `showRemainingTime` | `false` | *(config.json only)* Count down instead of up, with `"playing"` or while streaming. |
| `richInfo` | `true` | **Genres, rating and director** on the extra lines. |
| `linkButton` | `true` | **Link to the title's page.** |
| `letterboxdLink` | `false` | **Link to Letterboxd when it has the title.** Needs `linkButton`. |
| `textLines` | `"standard"` | **Text lines:** `"standard"`, `"short"`, `"detailed"` or `"custom"` ([details](#textlines)). |
| `customLines` | `{}` | The lines of `"custom"`, such as `{"episodeDetails": "{code} · {episodeTitle}"}` ([details](#textlines)). |
| `episodeInDetails` | `false` | **Also show S01E02 in the title line.** Only with Standard text lines. |

### streamTitle
- `"auto"`: the stream form ("Playing <title>") only while Discord shares your screen. Only Windows can tell; elsewhere
  `"auto"` changes nothing.
- `"always"`: the stream form all the time.
- `"off"`: never.

More: [On your streams](how-it-works.md#on-your-streams).

### textLines
These are the two lines under the title while the title is the activity name, and a film's cover text.

| Choice | Episode | Film |
|---|---|---|
| `"standard"` | `Sample Episode` / `Sample Arc · Drama, Comedy · ★ 8.3` | `2020 · Drama, Comedy` / `★ 7.1 · Dir. Sample Name` |
| `"short"` | `S01E02 · Sample Episode` / nothing | `2020` / `Dir. Sample Name` |
| `"detailed"` | `S01E02 · Sample Episode` / `Drama, Comedy · ★ 8.3 · on VLC media player` | `2020 · Drama, Comedy · 1:52:10` / `★ 7.1 · Dir. Sample Name · on VLC media player` |

`"custom"` uses `customLines`: `episodeDetails` and `episodeState` for an episode's two lines, `movieDetails`,
`movieState` and `movieCover` for a film's lines and cover text. A missing line is empty.

Placeholders:
- `{title}`, `{year}`, `{genres}`, `{rating}`, `{player}`, `{length}`
- `{director}` (films only)
- `{code}` (`S01E02`), `{season}`, `{episode}`, `{episodeTitle}`, `{seasonName}` (episodes only)

A part in `[ ]` drops out when a placeholder in it is empty, and each line is cut to 128 characters. The name, the pause
line, a song and a hidden title are never shaped.

## Titles & art

In the window, **Fix a match** holds `matchFixes`. **More** holds `tmdbApiKey` and `folderEpisodeNumbers`.

| Setting | Default | What it does |
|---|---|---|
| `episodeTitles` | `true` | **Look up episode titles.** |
| `catalogTitle` | `true` | **Use the catalog's spelling of titles.** |
| `animeTitles` | `"auto"` | **Anime titles:** `"auto"`, `"english"`, `"romaji"` or `"file"`. |
| `useFolderName` | `true` | **Use the folder name when the file is just an episode number.** Also names Blu-ray and DVD titles. |
| `matchFixes` | `[]` | **Fix a match:** one fix per title or file, made in the window ([fields](#matchfixes)). |
| `artworkAliases` | `{}` | *(legacy)* Old "search under another name" lines. Read once into `matchFixes`. |
| `artworkOverrides` | `{}` | *(legacy)* Old "pin a cover image" lines. Read once into `matchFixes`. |
| `tmdbApiKey` | `""` | **TMDB API key**, free at <https://www.themoviedb.org/settings/api>. TMDB is skipped without it. |
| `folderEpisodeNumbers` | `false` | **Number episodes by their place in the season folder.** |
| `artworkSources` | `["tmdb", "imdb", "cinemeta", "tvmaze", "anilist", "kitsu", "wikipedia"]` | *(config.json only)* Cover sources. The first in the list with an exact match wins. |
| `animeSources` | `["anilist", "kitsu"]` | *(config.json only)* Asked first for anime-style file names. |
| `episodeSources` | `["bulbapedia", "tmdb", "tvmaze", "cinemeta", "kitsu"]` | *(config.json only)* Episode-title sources, in order. |
| `artworkWaitMs` | `1500` | *(config.json only)* How long to hold the status back for a cover. |

### matchFixes
Each fix has:
- `match`: the title read from the file name, or with `"file": true` a file's exact name. A file fix wins.
- `entry`: a pinned IMDb, TMDB, TVmaze, AniList or Kitsu page. Or `search`: another name to search under.
- `cover`: an image address instead of the catalog's cover.
- `seasonOffset` and `episodeOffset`: added to the numbers read from the file.
- `label` and `poster`: how the window describes the entry.

How it works: [Fixing a match](how-it-works.md#fixing-a-match).

### Sources
The names for the lists above: `tmdb` (needs `tmdbApiKey`), `cinemeta`, `imdb`, `tvmaze`, `anilist`, `kitsu`,
`wikipedia` (last resort; Hebrew titles use he.wikipedia.org), `bulbapedia` (episode titles only) and `jikan`.

`jikan` is in no default list, because the public Jikan API closed on 2026-10-01. A Jikan you host yourself works: set
`jikanBase` and add `jikan` to the lists.

If a title still has no cover, the log says what each source returned.

## Privacy

| Setting | Default | What it does |
|---|---|---|
| `hideTitle` | `false` | **Hide what I'm watching.** |
| `showSongs` | `true` | **Show songs.** Off: songs and audiobooks give no status, are not opened and not looked up. |
| `hideFiles` | `[]` | **Never show these files.** It matches a file's path and name, and a song's title, artist and album ([how](#hidefiles)). |
| `pauseClearMinutes` | `30` | **Clear my status when paused for (minutes).** 0 = never. |
| `showArtwork` | `true` | **Look up cover art and titles online.** The update check has its own switch. |
| `disabledSources` | `[]` | **Services that may see your titles:** ids to never contact. Ids: `tmdb`, `imdb`, `cinemeta`, `tvmaze`, `anilist`, `kitsu`, `jikan`, `wikipedia`, `bulbapedia`. |

### hideFiles
- Entries ignore case, and `/` and `\` are alike.
- A plain entry hides a file whose whole path contains it: `Private`, `D:\Videos\Private`.
- An entry with `*` (any characters) or `?` (one character) must match the whole file name or the whole path: `*.xyz`.
- Dots and underscores count as spaces: `Secret Show` also hides `Secret.Show.S01E02.mkv`.
- A song is also matched against its title, artist and album.
- For Plex, Stremio, Jellyfin and Emby it is also matched against the title ("Show - S01E02 - Episode").
- For Plex, Jellyfin and Emby it is also matched against the file's path on the server and the Plex library's name:
  `Kids` hides a whole library called Kids.
- At most 100 entries of 300 characters.

## Advanced

| Setting | Default | What it does |
|---|---|---|
| `clientId` | `"1575219115981934734"` | **Discord application ID.** The default is the project's own, named MPRP. |
| `pollInterval` | `5000` | **Check every (ms).** |
| `plexJwt` | `false` | *(config.json only)* Sign in to Plex with its newer tokens, which last 7 days and are renewed in time. Takes effect at the next **Sign in to Plex**. |

For your own name and artwork, create an app at <https://discord.com/developers/applications> and paste its Application
ID as `clientId`. An install that saved the former default (`427863248734388224`) uses the current one.

While Discord and the window are closed, a check only looks whether Discord has started
([Resting](how-it-works.md#resting-while-discord-is-closed)).

### Discord art assets
*(config.json only.)* Keys of images uploaded to a Discord application of your own. The default application has none:
covers and player logos are sent as addresses.

| Setting | Default | What it does |
|---|---|---|
| `largeImageKey` | `"mpc-hc"` | Shown when no cover is found. |
| `smallImageKey` | `"mpc-hc"` | Small corner icon when a cover is shown. |
| `appName` | `"Media Player Classic"` | The images' hover text. |

While these are the defaults, players outside the MPC family show their own logo and name instead.

### File-name cleanup
*(config.json only.)* Smart mode strips release junk and finds titles, seasons and episodes. Basic mode applies only the
switches below.

| Setting | Default | What it does |
|---|---|---|
| `smartFormat` | `true` | Smart mode on or off. |
| `ignoreBrackets` | `true` | Hide `[Group]` style tags. |
| `replaceUnderscore` | `true` | Basic mode, or when smart mode finds no title. |
| `replaceDots` | `true` | Basic mode, or when smart mode finds no title. |

## Written by the program

You don't type these. The sign-ins on the **Players** tab and the window write them.

| Setting | Default | What it does |
|---|---|---|
| `plexToken`, `plexAccount`, `plexUser`, `plexServer`, `plexServerName`, `plexClient` | `""` / `0` | **Plex sign-in.** Empty `plexToken`: Plex is never contacted. |
| `plexKey` | `""` | The `plexJwt` sign-in's private key. A secret. |
| `stremioKey` | `""` | **Stremio sign-in.** Empty: Stremio is never contacted. |
| `jellyfinToken`, `jellyfinUser`, `jellyfinUserName`, `jellyfinServerName`, `jellyfinProduct`, `jellyfinDevice` | `""` | **Jellyfin / Emby sign-in.** Empty `jellyfinToken`: the server is never contacted. |
| `seenVersion` | (none) | Under `"app"`: the version whose changes the window last showed. |
| `welcomeSeen` | `false` | Under `"app"`: whether the welcome card was closed. **Restore defaults** shows it again. |

**Sign out** and **Restore defaults** end the sign-in on the service's side and remove these values, except
`plexClient` and `jellyfinDevice` (and `seenVersion`, which Restore defaults keeps).

On Windows the tokens and keys are kept encrypted for your user account. Only the same user on the same computer can read
them, and a value that can't be decrypted counts as signed out. macOS and Linux keep them as plain text. The window and
**Copy diagnostics** never show them.

## For testing
**Warning:** the `*Base` addresses redirect where titles and requests go. Point them only at a server you run yourself.

These point the online lookups somewhere else, or are read only by tests. A service switched off on the Privacy tab
stays off whatever address it has here.

| Setting | Default |
|---|---|
| `cinemetaBase` | `"https://v3-cinemeta.strem.io"` |
| `imdbSuggestBase` | `"https://v3.sg.media-imdb.com"` |
| `tvmazeBase` | `"https://api.tvmaze.com"` |
| `anilistUrl` | `"https://graphql.anilist.co"` |
| `kitsuBase` | `"https://kitsu.io/api/edge"` |
| `jikanBase` | `"https://api.jikan.moe/v4"` (the closed public API) |
| `wikipediaBase` | `"https://{lang}.wikipedia.org"` |
| `letterboxdBase` | `"https://letterboxd.com"` |
| `bulbapediaBase` | `"https://bulbapedia.bulbagarden.net"` |
| `requestGapMs` | `{"graphql.anilist.co": 250, "api.jikan.moe": 400}` (milliseconds between requests to a host) |
| `ignoreFiletype` | `true` (only the recorded parsing tests read it) |
