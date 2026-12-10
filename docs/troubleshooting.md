# Troubleshooting

Start with **Help > Run a check**. It says in a few lines what works and what does not. It never shows a title.

The [README](../README.md#-help) has the first checks. Every setting is in [All settings](config.md). Other pages are in
the [docs index](README.md).

## Nothing shows on Discord

The status line at the top of the window says what is going on.

**"No player found"**
1. Press **Set up the player connection**.
2. Restart mpv or IINA. IINA must be quit completely (IINA > Quit IINA).

**"Waiting for Discord"**
- Use the Discord desktop app, not the browser.
- Check that "Share my activity" is on ([where](../README.md#-getting-started)).
- "Discord on standby" is normal until something plays.

**"Discord refused the connection"**
- Close Discord and start it normally, not with "Run as administrator".

**"Watching MPRP" instead of the title**
- Turn on **Look > Show the title as the activity name**.

**The status is on the wrong Discord account**
- With Stable, PTB and Canary all open, it goes to the one that started first. Close the ones you don't use.

**You can't click your own buttons or links**
- Discord doesn't allow that. Others can click them.

**A Plex, Jellyfin, Emby or Kodi server on your network is not found (macOS 15 or later)**
- Answer **Allow** when macOS asks, or turn MPRP on under System Settings > Privacy & Security > Local Network.

**VLC**
- The window says when VLC refuses the password, or when another program uses port 8080. Change the port in VLC and in
  **Players > VLC web interface port**.

**Another player**
- mpv-based players such as mpv.net: add `input-ipc-server=mpvsocket` to the player's own `mpv.conf`. This was not tested
  with each of them.
- Players that drive MPC-HC, mpv or VLC, such as Syncplay, work as those players do.
- Streaming websites in a browser are not read.
- Linux: a player that isn't found probably has no MPRIS, or isn't on the list yet. Please report it.

**A song**
- A song without tags shows its file name, and songs get no cover.
- To keep songs off Discord, switch off **Show songs** (Privacy tab).

## Wrong title or no cover

1. While it plays, press **Wrong title or cover?** under the preview.
2. Search, pick the right entry and press **Use this** ([how](how-it-works.md#fixing-a-match)).

If a title still has no cover:
- Open the log (**Help** tab). It shows each title next to the file name it was read from, and what each catalog
  returned: `Playing: Sample Show · S01E02 (MPC-HC: "Sample.Show.S01E02.1080p.mkv")`
- A free TMDB key (**Titles & art > More**) improves some matches.

Text but no pictures in a third-party Discord app (Vesktop, Legcord and the like): use the official Discord app. Such
apps may not show covers. This has not been tried with MPRP.

## The status stays after I stop watching

It goes at the next check after the player stops. If it stays anyway:
1. Another player may still be paused. MPRP shows the first player that plays, else the first that is paused. Close it,
   or let **Clear my status when paused for N minutes** clear it. The window's status card names the player.
2. Plex, Jellyfin, Emby and Stremio notice a closed app on another device only after a few minutes. Wait.

## My stream doesn't say what I watch

While Discord shares your screen, MPRP sends "Playing Sample Show", so viewers see "Streaming Sample Show"
([how](how-it-works.md#on-your-streams)). If they don't:
1. Set **Look > Show the title on my streams** to *While Discord shares my screen* or *Always*.
2. Wait a few seconds after the stream starts.
3. Open **Help > Run a check** and read its Streams line. If it says Discord is not sharing while it is, choose *Always*
   and please report it.
4. On macOS and Linux the choice is *Always* or *Never*.
5. If a game or an emulator is running too, Discord may name the stream after it. Close it, or start the video first and
   the other program after.

## The window doesn't open

- Windows: run the program again, or right-click its tray icon > Open settings.
- macOS: click the menu bar icon > Open settings.
- Linux: run the program again.

## PotPlayer and Kodi

PotPlayer needs no setup. An old PotPlayer is named from its window title, so the Never show list can match only the file
name there, not its folder.

**Kodi**
1. In Kodi, turn on *Settings > Services > Control > Allow remote control via HTTP*, with a user name and password.
2. Enter the same on the **Players** tab. For a Kodi on another device, enter its address too.

- The window says when Kodi refuses the password.
- Kodi and VLC both use port 8080. If both run, change one.
- A pause shows at once with Kodi's *Allow remote control from applications on this system*, which is on by default (*on
  other systems* for a Kodi on another device). Otherwise it shows at the next check.

## Plex

- The window says when the server can't be reached or Plex refused the sign-in. Then sign out and in again on the
  **Players** tab.
- A server on your network that isn't found: set **Players > Plex server address**, for example
  `http://192.168.1.20:32400`.
- The status can lag a few seconds behind. Only your own playback is shown.

![Signing in to Plex](images/window-plex.jpg)

## Stremio

- A video shows up within about 20 seconds. Pausing takes the status down.
- Only videos with a catalog entry are shown. Local files and add-ons without one are not.
- Newer Stremio apps can show a Discord status of their own. Turn that off in Stremio's settings, or you may see two.

## Jellyfin and Emby

- Type the address the way you open the server in a browser; a path (reverse proxy) is fine.
- The window says when the server can't be reached or refused the sign-in.
- Jellyfin: enter the 6-digit code in a Jellyfin app (profile > Quick Connect). If Quick Connect is off, or for Emby,
  use **Use a password instead**.
- Only your own playback is shown, and the status can lag a few seconds.

## Where are my settings? How do I remove it?

**Advanced > Maintenance > Open settings folder** opens the folder with the settings, log, cover cache and stats:
- Windows: `%LOCALAPPDATA%\MPRP`
- macOS: `~/Library/Application Support/MPRP`
- Linux: `$XDG_DATA_HOME/MPRP`, else `~/.local/share/MPRP`

To uninstall:
1. On the **Players** tab, sign out of Plex, Stremio and Jellyfin / Emby. If MPRP stays on Plex's *Authorized Devices*
   page, delete its entry there.
2. Turn off "Start with Windows" or "Start at login" (General tab).
3. Quit the program, then delete the program and the settings folder.

**Set up the player connection** leaves its changes in place: the MPC-HC and MPC-BE web interface, the line in
`mpv.conf`, VLC's web interface and IINA's option. Switch them off in the player if you want them gone.

## Updates

- MPRP checks as it starts and every six hours. Switch it off under **General > Updates**.
- **Window open:** it asks, with what is new. After **Not now**, a line at the top keeps saying so, and **See what's new**
  brings the question back.
- **Window closed:** a notification says when an update is available, installed, or failed and the old version is back.
- **Install automatically** (Windows and Linux, on by default): the update installs itself once nothing is playing and no
  settings window is open. Until then the Windows tray icon shows a red dot. **Install** (General > Updates) does it
  at once.
- **macOS:** the window links to the download.
- If the new version does not start within half a minute, the old one is put back and a notice says so.
- Windows 11: Smart App Control ([below](#is-the-download-safe)) can stop a new version from starting.

**Installed before the rename to MPRP?** The program file renames itself from `MPCvibedRPC.exe` to `MPRP.exe` (Linux:
`MPCvibedRPC-linux-*` to `MPRP-linux-*`) at the next start. A shortcut or pin you made to the old file needs making again.
A file you named yourself keeps its name.

## Is the download safe?

The program isn't code-signed. Windows may say "Windows protected your PC" the first time (More info > Run anyway), and an
antivirus program may flag a new version for a while.

Check the file before you allow it. [SECURITY.md](../SECURITY.md#checking-a-download) says how.

**Smart App Control** (Windows 11, under Windows Security > App & browser control) blocks programs that are not
code-signed until Microsoft knows them, with no *Run anyway* choice, and each new version starts unknown. Where it is on,
the program may not start, and an update may fail and put the old version back. The only way around it is to turn Smart App
Control off, which lowers the protection for every program: think twice before you do that for MPRP.
Microsoft describes it in [SmartScreen reputation](https://learn.microsoft.com/windows/apps/package-and-deploy/smartscreen-reputation).

## Reporting a problem

On the **Help** tab, **Copy diagnostics** copies the version, the settings you changed, how the current title was found
and the recent log. It names the titles and file names you played, because that is how a wrong title is traced. Folder
paths, sign-ins and keys are left out.

Look it over, then paste it into a [new issue](https://github.com/CptPakundo/MPRP/issues/new/choose).

Plex, Stremio, Jellyfin, Emby and Kodi have not all been tried with real accounts and apps
([what was tried](how-it-works.md#what-has-been-tried)). Reports are welcome.
