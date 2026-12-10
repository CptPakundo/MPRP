# How it works

What shows on Discord, how titles and covers are found, and how each player is read.

Every setting is in [All settings](config.md). Problems are in [Troubleshooting](troubleshooting.md). Other pages are in
the [docs index](README.md).

## The window and the menu

The tray menu (Windows) and the menu bar menu (macOS) show what plays, or why nothing shows. They also let you open the
settings, stop showing on Discord, hide what you watch, and quit. Linux has no tray icon: keep the window open or
minimised, or let the program start at login. Running it again opens the window.

Settings save as you change them. **Restore defaults** (Advanced > Maintenance) resets them all, after asking.
It also signs you out everywhere and clears your fixes, your TMDB key and your Never show list.

Closing the window with its X quits the program. On macOS it closes to the menu bar. Minimizing it on Windows sends it to
the tray.

## What shows on Discord

### Watching
Your status reads "Watching <title>" with Discord's progress bar. Discord can't freeze that bar, so while paused you get a
text bar instead: `⏸ ▰▰▰▰▰▰▱▱▱▱▱▱ 25:00 / 50:00`.

**Look > Style** switches to the classic "Playing" look.

### The text lines
The second line shows the episode's title (the season and episode are in Discord's badge), or a movie's year.

**Look > Text lines** chooses between Standard, Short, Detailed and Custom lines of your own.
[Details](config.md#textlines).

### Links
With **Look > Link to the title's page** on (the default), a title found in a catalog gets links:
- Both text lines and the cover open the title's page (IMDb, AniList, ...), next to a "View on IMDb" style button.
- A second button opens another page of the title, when there is one.

Others can click them on your profile. Discord doesn't let you click your own. The player's logo opens the player's site,
match or not. If Discord refuses the links, that title is sent without them.

**Look > Link to Letterboxd when it has the title** (off by default) points them at Letterboxd instead. It asks
letterboxd.com once per title, by the IMDb or TMDB id, never the file name.

### Preview
While a status shows, the block at the top of the window shows how it looks on Discord. **Wrong title or cover?** below it
opens [Fix this match](#fixing-a-match).

### Music
A song played in a video player shows as "Listening to", with its title, artist and album from the file's tags (MP3, FLAC,
Ogg Vorbis, Opus and M4A). Without useful tags, or in another format, it shows the file name; on a slow drive it may do so
for a moment first. If you have entries under **Never show these files**, nothing shows until the tags are read, and a drive
that does not answer also holds back the songs after it. Kodi's songs and radio show what Kodi says is playing.

Songs from Plex, Jellyfin and Emby show what the server says, from any of your devices, so also music you play on your phone.

Nothing is looked up online, so a song has no cover. With the title hidden it reads "Listening to music". A video playing
in another player comes first. To keep songs off Discord, switch off **Show songs** (Privacy tab).

### Clearing and reconnecting
The status goes away when you stop or close the player. If Discord restarts, MPRP reconnects by itself.

### Updates and the log
After an update the window shows what's new once. How updates work: [Troubleshooting > Updates](troubleshooting.md#updates).

The log is `mprp.log`, also on the **Help** tab.

## Titles and covers

### Clean titles
MPRP strips release junk (BluRay, 1080p, x265, release groups, ...) and reads the title, year, season and episode from
file names such as `Show.Name.S05E14.720p.HDTV.x264-GRP.mkv` or `[Group] Show Name - 05 [1080p].mkv`.

A website in front or at the end, and "Full Movie Download", are cut. If a catalog spells the title differently, that
spelling is shown. **Titles & art > Use the catalog's spelling of titles** turns that off.

### Where covers come from
The title is looked up on every cover source that is on, at once. The highest-priority source with a match wins:
1. TMDB, only with your own free API key (**Titles & art > More**)
2. IMDb
3. Cinemeta
4. TVmaze
5. AniList and Kitsu (first for anime-style names)
6. Wikipedia, as a last resort

A wrong cover is worse than none, so loose guesses are rejected. If a lookup is slow, the status appears first and
refreshes when the cover arrives.

**Privacy > Look up cover art and titles online** off stops every lookup, so there are no covers and no episode titles.
Otherwise the title from your file name is sent to these services. Each has its own switch.

### Seasons
If a file names a season (`S04`), MPRP uses that season's own poster and name when the catalog has them. If it can't
place the season, you get the show's poster and no season name, never a guess.

### Episode titles
A file with an episode number but no name (`Show.Name.Ep03.mkv`) gets its title looked up and shown as
the episode title. If the file's numbering doesn't match the catalog, you keep the plain `E03`.

**Titles & art > Look up episode titles** turns it off.

### Info lines
A movie shows its year, genres, rating and director. An episode shows its title, genres and rating. If no catalog has
them, the line is left out. **Look > Genres, rating and director** turns it off.

### Anime titles
For anime found on AniList, **Titles & art > Anime titles** chooses the name shown: the closest to your file name (the
default), always English, always romaji, or your file's spelling.

### Odd file names
Names with edition notes, release-site banners, daily dates, four-digit anime episodes and Japanese episode marks are
read correctly. Camera and screen-recording names, bare numbers and bare dates are never looked up, unless you name them
in [Fix a match](#fixing-a-match).

A stream without a title of its own is named by the last part of its web address. What follows a `?` or `#` and any
`user:password@` is left out, so it does not show on Discord or in a catalog search.

### Folder names
When a file name is only an episode number (`S01E02.mkv`), the folder's name is used as the show
(`...\Show Name\Season 1\S01E02.mkv`). `Season N` folders and generic folders such as `TV` are skipped.
**Titles & art > Use the folder name when the file is just an episode number** turns it off.

### Blu-ray and DVD
A disc's files are named by number (`BDMV\STREAM\00062.m2ts`). With the folder-name switch on, the title comes from the
folder that holds `BDMV` or `VIDEO_TS`, or for a disc in a drive, from the disc's own title or label.

### Fixing a match
Wrong title or cover? While it plays, choose **Wrong title or cover?** under the preview.

1. **Fix this match** shows what the file was read as. Search, pick the right entry, and press **Use this**.
2. Choose whether the fix is for every file read as that title, or only this file.
3. Optionally pick another cover, or an image address of your own.
4. **Episodes don't line up?** adds an offset to the numbers read from the file. A second season numbered from 1 in the
   files but from 13 in the catalog needs +12.
5. **Undo** takes the fix back.

**Tell the project about this** is only if you choose it. It shows a short report: the file name (never its folder), what
it was read as, your fix and the version. You copy it and post it yourself. The program sends nothing.

**Titles & art > Fix a match** lists every fix with **Edit** and **Remove**. **Add a fix** makes one for a title that is
not playing. Type only the title the log shows after `Playing:`, without year, season or episode: `Sample Show`.

## On your streams

When you share your screen, Discord names the stream after your *Playing* status and no other kind. So while Discord
shares your screen, and only then, MPRP sends "Playing Sample Show", and viewers see "Streaming Sample Show". The usual
status comes back when the stream ends. Music stays "Listening to", and a hidden title stays hidden.

**Look > Show the title on my streams:**
- Windows: *While Discord shares my screen* (the default), *Always* or *Never*. The tray menu has a tick for it.
- macOS and Linux: MPRP can't tell when you share, so *Always* or *Never*.

On Windows, MPRP only reads which Discord work is running and Windows' own record of which program captures the screen.

If a stream still has no name: [Troubleshooting](troubleshooting.md#my-stream-doesnt-say-what-i-watch).

## Privacy

- **Hide what I'm watching** shows only "Watching a video" or "Listening to music" with the progress bar. No title, cover or button, and nothing
  is looked up.
- **Never show these files** takes folders, names, artists or wildcards, such as `Private` or `*.xyz`. A listed file shows no
  status and is never looked up. [How entries match](config.md#privacy).
- **Services that may see your titles:** each online service has its own switch. A switched-off service is never
  contacted.
- **Clear my status when paused for N minutes** takes the status down after a long pause (30 by default, 0 = never). It
  comes back when you play again or seek.
- **Clear cover cache** forgets everything that was looked up.
- **Recent connections** lists every address outside this computer that MPRP sent a web request to, never what was
  asked. Every address is in [SECURITY.md](../SECURITY.md#where-it-connects).
- **Your stats** (Help tab) are numbers only, never titles, kept on this computer. **Reset stats** starts over.

There is no analytics or tracking. File paths are never sent.

## Players in detail

| Player | How it is read | What you do |
|---|---|---|
| MPC-HC, MPC-BE | Its web interface | Press **Set up the player connection** |
| MPC-QT | Its own connection | Nothing |
| mpv | Its JSON IPC | Press **Set up the player connection**, then restart mpv |
| IINA (macOS) | Its mpv core | Press **Set up the player connection**, then reopen IINA |
| VLC | Its web interface, with a password | [VLC setup](#vlc-setup) |
| Linux video players | MPRIS over D-Bus | Nothing |
| PotPlayer (Windows) | The messages it offers for remote control | Nothing |
| Kodi | Its web server | Turn on remote control in Kodi, and enter the user name and password on the **Players** tab |
| Plex | Your Plex Media Server | [Plex](#plex) |
| Stremio | Your Stremio account's library | [Stremio](#stremio) |
| Jellyfin, Emby | Your own server's sessions | [Jellyfin and Emby](#jellyfin-and-emby) |

**The setup button** changes the player's own settings for you. For MPC-HC and MPC-BE it closes and reopens the player,
and the web interface it switches on answers this PC only. By hand: MPC-HC under Options > Player > Web Interface, mpv
with `input-ipc-server=mpvsocket` in `mpv.conf`.

**Linux** players are found through MPRIS: VLC, Celluloid, Haruna, SMPlayer, GNOME Videos (Totem), Showtime, Clapper,
Dragon Player, Kodi, Parole, Xplayer, QMPlay2, MPC-QT, and mpv with the mpv-mpris script. Music players and web
browsers are left out. **Players > Find video players through MPRIS** switches it off.

**Kodi:** in Kodi, Settings > Services > Control > Allow remote control via HTTP. For a Kodi on another device, enter its
address too.

### Which player shows
MPRP shows the first player that plays a video. If none does, the first that plays music, then the first that is paused.
It asks them in this order:
1. MPC-HC, MPC-BE and MPC-QT
2. mpv, then IINA
3. VLC, once its password is set
4. The MPRIS players (Linux)
5. PotPlayer (Windows)
6. Kodi, once its password is set
7. Plex, Stremio, then Jellyfin / Emby, each only while you are signed in

Players are checked every 5 seconds (**Advanced > Check every**). mpv, IINA, Kodi and the Linux players also report a
pause or seek at once. Kodi does so by itself on this PC; for a Kodi elsewhere, turn on its "Allow remote control
from applications on other systems".

### VLC setup
- **With the button:** it switches the web interface on, sets a password and fills it in. It keeps a password and port you
  already set. If something has to change, a running VLC is closed and reopened.
- **By hand:** Tools > Preferences > All > Interface > Main interfaces: tick Web. Under Lua > Lua HTTP, set a password.
  Copy it to **Players > Connection details > VLC web interface password**.

### Plex
1. Press **Players > Sign in to Plex**. Plex opens in your browser, and you approve the sign-in there. MPRP never sees
   your password.
2. MPRP follows your server. To use another, choose it under the button. Set **Plex server address** only when this
   computer can't reach the server at the addresses plex.tv lists.

It reads only titles, episode numbers, a song's artist and album, and the position of what you play, on any of your devices.
On your own server only your own playback shows. Photos never do.

**Sign out** ends the sign-in at plex.tv. MPRP may stay listed on Plex's *Authorized Devices* page: delete its entry there.

### Stremio
Press **Players > Sign in to Stremio**. Stremio opens in your browser, and you approve a code there. MPRP never sees your
password.

Stremio has no live "now playing" for other apps, so MPRP reads your account's library every 20 seconds. A video shows up
within about that time, and a pause or stop takes the status down. **Sign out** ends the session on Stremio's side.

### Jellyfin and Emby
1. Type your server's address on the **Players** tab.
2. Jellyfin: enter the 6-digit code the window shows in a Jellyfin app or web page where you are signed in
   (profile > Quick Connect).
3. Emby, or Jellyfin with Quick Connect off: the window asks for your user name and password. The password goes to your own
   server once and is never stored.

MPRP asks the server every 5 seconds. Only your own sessions count, [songs](#music) and audiobooks too. Photos are skipped.
**Sign out** ends the session on the server.

## Resting while Discord is closed

While Discord is not running and the settings window is closed, MPRP rests: no player is asked, and no server or account
is followed. Everything picks up at the next check once Discord starts, or at once when you open the window.

## What has been tried

- **Real:** the real program with the real player or service on that system.
- **CI:** GitHub's test machines, every week and before every release, with a stand-in for Discord.

| Player or service | System | How |
|---|---|---|
| MPC-HC 2.8.3 | Windows 11 | Real |
| MPC-BE 1.9.1, MPC-QT 26.07, mpv 0.41.0, VLC 3.0.24 | Windows 11 | Real |
| PotPlayer, Kodi | Windows | Real, with a generated test video |
| Kodi | macOS, Linux, another device | Only against a stand-in |
| mpv, VLC, mpv-mpris, Celluloid | Linux | CI. A real desktop: not yet. |
| Blu-ray and DVD titles | Any | Made-up disc folders. A real disc was recognised once. |
| mpv, IINA | macOS | CI. IINA on a real Mac: once, by a tester. |
| Plex | Any | CI, with the official server. A real Plex account and apps: not yet. |
| Stremio | Any | Against a stand-in. A real Stremio account: not yet. |
| Jellyfin, Emby | Any | CI, with the official server images. A real server and apps: not yet. |

### Not yet tried for real
If you have the setup, try one and report the result.
- A pinned taskbar button of the settings window.
- A viewer seeing "Streaming <title>" with no other Playing program running.
- The update dialog, the tray's update notice, and the tray icon at 200 % display scaling.
- Update notices on Linux and macOS.
- **Copy diagnostics** in a normal browser window.
- **Start with Windows** after it was switched off in Task Manager's Startup list.
- An install from before the rename on a real system.
- **Set up the player connection** end to end for MPC-HC.
- MPC-QT's multi-window mode, and mpv on a real Linux desktop.
- The settings window in Chrome, Brave or Vivaldi instead of Edge.
- Plex sign-out against plex.tv.
- A Blu-ray's volume label read from a real drive.
