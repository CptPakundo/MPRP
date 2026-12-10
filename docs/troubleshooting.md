# Troubleshooting

Problems and questions, by player and service. The [README](../README.md#-help) has the first checks, and every setting
is listed in [All settings](config.md). **Help > Run a check** tells you in a few lines what works and what does not
(Discord, your players, the cover catalogs and updates); it never shows a title. Every other page is listed
in the [docs index](README.md).

## Nothing shows on Discord

- The status line at the top of the window says what is going on. "No player found": press **Set up the player
  connection**. mpv and IINA read their settings when they start, so restart them afterwards.
- IINA isn't found: after setting it up, quit IINA completely (IINA > Quit IINA) and open it again.
- MPC-QT needs no setup (it is read through its own connection); MPC-BE is set up like MPC-HC, with the same button.
- macOS 15 or later: a Plex, Jellyfin, Emby or Kodi server on your home network can't be reached until you allow it.
  Answer **Allow** when macOS asks, or turn MPRP on under System Settings > Privacy & Security > Local Network.
- "Discord on standby" is normal: showing is on, and the program contacts Discord only once something plays. If it
  stays on "Waiting for Discord" while a video plays, use the Discord desktop app (not the browser) and check that
  "Share my activity" is on ([where](../README.md#-getting-started)).
- "Discord refused the connection": Discord runs as administrator and this program doesn't, so Windows keeps them
  apart. Close Discord and start it normally (not with "Run as administrator", and without that setting in its
  shortcut).
- More than one Discord (Stable, PTB, Canary) open: the status goes to the one that started first, which may be signed
  in to another account. Close the ones you don't use.
- You can't click your own "View on ..." button or links on your profile; that's how Discord works. Others can.
- "Watching MPRP" instead of the title: turn on **Look > Show the title as the activity name**. The
  name after "Watching" is the Discord application's name unless that switch puts the title there.
- mpv-based players (mpv.net, for example) can be read like mpv when they open the same connection: add
  `input-ipc-server=mpvsocket` to that player's own `mpv.conf` (not tested with each of them). Players that drive
  MPC-HC, mpv or VLC, such as Syncplay, work as those players do. Streaming websites in a browser are not read.
- VLC: the window says when VLC refuses the password, or another program uses its port (8080). Change the port in VLC
  and in **Players > VLC web interface port**.
- Linux: a player that isn't found probably doesn't offer MPRIS, or isn't on the list yet (music players and browsers
  are left out on purpose). Please report it.
- Music (a song in a video player: `.mp3`, `.flac` and the like) shows as "Listening to" with the title, artist and album
  from the file's tags (MP3, FLAC, Ogg Vorbis, Opus, M4A). A song without tags, or in another format, shows its file
  name. It is not looked up in the catalogs, so it gets no cover.

## PotPlayer and Kodi

- PotPlayer (Windows) needs no setup: it is read through the window messages it offers for remote control. An old
  PotPlayer that doesn't send the file's path is named from its window title instead, so the Never show list can only
  match the file name there, not its folder.
- Kodi: turn on *Settings > Services > Control > Allow remote control via HTTP* in Kodi, with a user name and password,
  and enter the same on the **Players** tab (the address too, for a Kodi on another device). The window says when Kodi
  refuses the password, or when something else answers at the address.
- Kodi's web server uses port 8080, like VLC's: if both run, change one of them.

- On Linux, Kodi is also found through MPRIS without any of this.
- A pause in Kodi shows at once when Kodi's *Allow remote control from applications on this system* is on (the
  default; *on other systems* for a Kodi on another device): its notifications come on port 9090. Without it, the
  pause shows at the next check, within 5 seconds.
- Both are tested with the real players on GitHub's Windows test machines (a fresh install, a test video playing), not
  yet on a real desktop. Kodi on macOS, on Linux and on another device was only tried against a stand-in.

## Plex

- The window says when the server can't be reached, or Plex refused the sign-in (then sign out and in again on the
  **Players** tab).
- A server on your network that isn't found: put its address in **Players > Plex server address**, for example
  `http://192.168.1.20:32400`.
- Plex apps report every few seconds, so the status can lag that much behind. On your own server only *your* playback
  is shown; music and photos never are.
- Tried with the official Plex Media Server on GitHub's test machines. A real Plex account and real Plex apps haven't
  been tried yet; reports are welcome.

![Signing in to Plex](images/window-plex.jpg)

## Stremio

- Stremio's player saves where you are in your library when you start, pause or stop, and every 180 seconds while it
  plays (90 seconds in older Stremio apps). The program reads that, so a video shows up within about 20 seconds, and
  pausing takes the status down (the library doesn't tell a pause from a stop). If Stremio is closed without a word,
  the status goes after about four minutes.
- Only videos with a catalog entry are in the library; local files and add-ons without one aren't shown.
- Newer Stremio apps can show a Discord status of their own. Turn that off in Stremio's settings, or you may see two.
- Tried against a stand-in for Stremio's servers only. A real Stremio account hasn't been tried yet; reports are
  welcome.

## Jellyfin and Emby

- Type the address the way you open the server in a browser; `http://` is added if missing, and a path (for a reverse
  proxy) is kept. The window says when the server can't be reached or refused the sign-in.
- Jellyfin: press **Sign in**, then enter the 6-digit code in a Jellyfin app or web page where you are already signed
  in (profile > Quick Connect). **Use a password instead** is there if Quick Connect is off. Emby has no Quick Connect:
  use your user name and password. The password goes to your own server once and is never stored.
- Only your own playback is shown, even if you are an administrator; music, audiobooks and photos never are. The server
  is asked every 5 seconds, so the status can lag that much behind.
- Tried with the official Jellyfin and Emby server images on GitHub's test machines. A real server and the real apps
  haven't been tried yet; reports are welcome.

## The status stays after I stop watching

The status goes at the next check after the player stops, or stays paused at the very end of the file. A player that
was closed, or does not answer, is asked once more a second later first. While nothing plays, the status is cleared
again once a minute, so a clear that Discord missed cannot linger. Quitting the program always takes it down too:
Discord drops a program's status when it disconnects.

If one stays anyway:
- **Another player still answers.** The program shows the first player that plays, else the first that is paused. A
  second player left paused on a file keeps showing as paused (until **Clear my status when paused for N minutes**).
  The window's status card names the player.
- **A server player hasn't reported yet.** Plex, Jellyfin, Emby and Stremio learn that an app on another device was
  closed only when its reports stop or the server drops its session: a Plex player goes after 3 minutes without a
  report, a Jellyfin session that still says it plays after 5, a Stremio one after up to 4.

## My stream doesn't say what I watch

While Discord shares your screen, the program sends "Playing Sample Show" so that viewers see "Streaming Sample Show"
([why and how](how-it-works.md#on-your-streams)). If they do not:
- **Look > Show the title on my streams** must be *While Discord shares my screen* or *Always* (it also has a tick in
  the tray menu).
- **Help > Run a check** says in its Streams line whether the program can tell here, and whether Discord is sharing
  now. If it says Discord is not sharing while it is, a new Discord version may name its threads differently: choose
  *Always* until the program is updated, and please report it. On macOS and Linux the program cannot tell, so the
  choice there is *Always* or *Never*.
- The change takes a few seconds after the stream starts: Discord's own preview pictures in the share dialog count as
  captures too, so the program waits three seconds before it believes one.
- **A game or an emulator is running too:** Discord may name the stream after its Playing status instead, and nothing
  the program can set changes that. Close the other program, or start the video first and the other program after.

## The window doesn't open

Run the program again, or right-click its tray icon > Open settings. On macOS, click the menu bar icon > Open settings
or open the app again; on Linux, run the program again. Closing the window with its X quits the program (macOS: it
stays in the menu bar); minimizing it on Windows sends it to the tray.

## Wrong title or no cover

The log (**Help** tab, or `mprp.log` in the settings folder) shows each title next to the file name it was read
from, for example `Playing: Sample Show · S01E02 (MPC-HC: "Sample.Show.S01E02.1080p.mkv")`, and lists what each catalog
returned. While it plays, **Wrong title or cover?** under the preview opens Fix this match: search, pick the right
entry, and the fix applies to every file read as that title or to that file only ([how](how-it-works.md#fixing-a-match)). A free
TMDB key (**Titles & art > More**) improves some matches. A show found only by TVmaze can take about a minute to get its
cover the first time: TVmaze answers a search slowly until it has it cached.

Text but no pictures on the card in a third-party Discord app (Vesktop, Legcord and the like): such apps may not show
cover images from outside addresses; the official Discord app does. This was reported for a similar program and has
not been tried with MPRP.

## Where are my settings? How do I remove it?

Everything is in `%LOCALAPPDATA%\MPRP` (macOS: `~/Library/Application Support/MPRP`; Linux:
`$XDG_DATA_HOME/MPRP`, else `~/.local/share/MPRP`): settings, log, cover cache, your stats, and the window's own
browser profile (your regular browser is left alone). **Open settings folder** (**Advanced > Maintenance**) opens it. Every setting with its
default is in [docs/config.md](config.md).

To uninstall:

1. Sign out of Plex, Stremio and Jellyfin / Emby on the **Players** tab first. That ends the sign-in on their
   side too (Plex: as far as plex.tv answers). This program may still be listed on Plex's *Authorized Devices* page
   (in your Plex account settings); you can delete its entry there.
2. Turn off "Start with Windows" / "Start at login" (General tab).
3. Quit the program, then delete the program and the settings folder above.
4. The player settings that **Set up the player connection** switched on are left as they are: the MPC-HC and MPC-BE
   web interface, the line in `mpv.conf`, VLC's web interface and IINA's option. Switch them off in the player if you
   want them gone.

## Updates

- **When it checks:** as the program starts, and every six hours while it runs. Switch it off under
  **General > Updates**.
- **With the window open:** the window asks at once, with what is new: **Update now** or **Not now**. It asks once for
  each version; after **Not now** a line at the top of the window keeps saying so, and its **See what's new** button
  brings the question back.
- **Without the window:** a notification says once that a new version is available (when it does not install itself),
  that it installed itself, or that it failed and the old version is back. Click it to open the window. Windows shows
  it next to the tray icon, Linux through the desktop's notification service (none: no notification), macOS through
  the notification centre, which asks once whether MPRP may notify (System Settings > Notifications).
- **Automatic install** (Windows and Linux; **Install updates automatically**, on by default): the update installs
  itself as soon as nothing is playing and no settings window is open (the program then runs minimised to the tray, or
  was started at login), restarts in the tray and says so once. Closing the window quits the program on Windows and
  Linux, so an update only installs itself while it runs without its window. Until then the
  tray icon (macOS: the menu bar icon) shows a red dot. **Update now** in the window does it at once.
- **Safety:** every update is checked against its checksum. The copy that installed it waits until the new version has
  come up; if it has not within half a minute, the old version is put back and started again, and a notice says so.
  That version is not installed by itself a second time (a newer one is). On Windows 11, Smart App Control ([below](#is-the-download-safe)) can
  be why a new version does not start.
- **macOS:** the window links to the download.
- **Installed before the rename to MPRP?** The program file renames itself from `MPCvibedRPC.exe` to `MPRP.exe` (Linux:
  `MPCvibedRPC-linux-amd64` to `MPRP-linux-amd64`, and the same for arm64), at the next start, or about a minute after
  the update to this version. Start with Windows follows by itself; a shortcut or a pin you made to the old file needs
  making again. A file you named yourself keeps its name. If a different `MPRP.exe` is already in that folder, or the
  folder cannot be written to (Program Files without the rights), the file keeps the old name and still works.
- After an update the window shows what's new once; the version number at the bottom of the window shows every version.

## Is the download safe?

The program isn't code-signed, so Windows may say "Windows protected your PC" the first time (More info > Run anyway),
and an antivirus program may flag a new version for a while. Check the file before you allow it: each release file has
a `.sha256` checksum and a signed build record, and [SECURITY.md](../SECURITY.md#checking-a-download) says how to check
them.

**Smart App Control** (Windows 11, under Windows Security > App & browser control) blocks programs that are not
code-signed until Microsoft's reputation service knows them, without a *Run anyway* choice, and each new version
starts unknown. Where it is on, the program may not start, and an update may fail and put the old version back.
Microsoft describes it in [SmartScreen reputation](https://learn.microsoft.com/windows/apps/package-and-deploy/smartscreen-reputation).

## Reporting a problem

On the **Help** tab, **Copy diagnostics** copies the version, the settings you changed, how the current title was found
(the file name, what was read from it, which catalog matched) and the recent log. It names the titles and file names you
played (that is how a wrong title is traced); folder paths, sign-ins and keys are left out. Paste it into a
[new issue](https://github.com/CptPakundo/MPRP/issues/new/choose).
