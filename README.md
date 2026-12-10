<div align="center">

<img src="docs/images/icon.png" width="96" height="96" alt="">

# MPRP

<sub>Media Player Rich Presence</sub>

**Show what you're watching on Discord.**<br>
A tiny app that turns what your video player plays into a Discord status: the title, the episode, the cover and a
progress bar that keeps up.

<p>
<a href="https://github.com/CptPakundo/MPRP/releases/latest/download/MPRP.exe"><img alt="Download for Windows" src="https://img.shields.io/badge/Download_for_Windows-5865f2?style=for-the-badge"></a>
<a href="https://github.com/CptPakundo/MPRP/releases/latest/download/MPRP-macos.zip"><img alt="Download for macOS" src="https://img.shields.io/badge/Download_for_macOS-5865f2?style=for-the-badge"></a>
<a href="https://github.com/CptPakundo/MPRP/releases/latest/download/MPRP-linux-amd64"><img alt="Download for Linux" src="https://img.shields.io/badge/Download_for_Linux-5865f2?style=for-the-badge"></a>
</p>

<sub>Linux on ARM: <a href="https://github.com/CptPakundo/MPRP/releases/latest/download/MPRP-linux-arm64">MPRP-linux-arm64</a> · <a href="https://github.com/CptPakundo/MPRP/releases/latest">All files and what's new</a></sub>

<p>
<a href="https://github.com/CptPakundo/MPRP/releases"><img alt="Downloads" title="GitHub's count of release downloads (it includes the project's own release checks)" src="https://img.shields.io/github/downloads/CptPakundo/MPRP/total?color=444"></a>
<a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/github/license/CptPakundo/MPRP?color=444"></a>
</p>

<img src="docs/images/window-main.jpg" width="420" alt="The settings window: what is playing, and a preview of the status as Discord shows it">

<sub>MPC-HC · VLC · mpv · Kodi · Plex · and [more](#-players)</sub>

</div>

<sub>Made with AI: the code, tests and docs were written by Claude (Anthropic) from the maintainer's prompts and testing. [How that works](docs/ai.md).</sub>

## ✨ What you get

- 🎬 **"Watching Sample Show"** on your profile, with the episode, its title and a progress bar that follows seeking
  and pausing.
- 🧹 **Clean titles** from messy file names: `Show.Name.S01E02.1080p.WEB-DL.x265-GRP.mkv` becomes *Show Name · S01E02*.
- 🖼️ **Cover art, episode names and ratings** from free catalogs.
- 🎯 **Fix a match** from the window when a title or cover is wrong.
- ✏️ **Text lines your way**, and links to the title's page.
- 📡 **On your streams**: Discord says "Streaming Sample Show" while you share your screen on Windows.
- 🎵 **Songs too**: "Listening to", with the artist and album.
- 🔒 **Private by design**: hide titles, folders or songs, or turn all lookups off.
- 🪶 **Small**: one file of about 10 MB, nothing to install, and it updates itself (macOS: a download link).

## 🚀 Getting started

You need the **Discord desktop app** with *User Settings > Activity Privacy > "Share my activity"* turned on. Without
it nothing shows. (It is under *Games & Apps*, or *Activity Settings* in older Discord versions.)

**Windows 10 and 11**

1. Download **MPRP.exe** and run it.
2. SmartScreen may warn, because the program isn't code-signed. Choose *More info > Run anyway*. On some Windows 11 PCs
   Smart App Control blocks it without that choice ([what then](docs/troubleshooting.md#is-the-download-safe)).
3. Play something. If your player isn't found, press **Set up the player connection** in the window.

**macOS 13 or later**

1. Download **MPRP-macos.zip**, open it and move the app to Applications.
2. The app isn't notarized, so it won't open the first time. In *System Settings > Privacy & Security*, choose
   **Open Anyway**.
3. It lives in the menu bar. For IINA, press **Set up the player connection** once and reopen IINA.

**Linux**

1. Download **MPRP-linux-amd64** (or `-arm64`), make it executable with `chmod +x` and start it.
2. Most players are found by themselves. For mpv, press **Set up the player connection**.
3. There is no tray icon: closing the window quits the program.

The settings open from the tray icon (menu bar on macOS). **Start with Windows** (*Start at login* elsewhere) is on the
**General** tab.

**Plex, Stremio, Jellyfin and Emby**: sign in on the **Players** tab. For Jellyfin and Emby, enter your server's
address first.

**Kodi**: turn on *Settings > Services > Control > Allow remote control via HTTP*, with a user name and password,
then enter them on the **Players** tab.

## 📺 Players

| Player | Windows | macOS | Linux | Setup |
|---|:---:|:---:|:---:|---|
| MPC-HC | ✓ | | | one click |
| MPC-BE | ✓ | | | one click |
| MPC-QT | ✓ | ✓ | ✓ | none |
| mpv | ✓ | ✓ | ✓ | one click |
| VLC | ✓ | ✓ | ✓ | one click on Windows and macOS, none on Linux |
| IINA | | ✓ | | one click, then reopen IINA |
| PotPlayer | ✓ | | | none |
| Kodi | ✓ | ✓ | ✓ | web server on, then the Players tab |
| Celluloid, Haruna, SMPlayer, GNOME Videos, Clapper and more | | | ✓ | none |
| Plex (any app, web or TV) | ✓ | ✓ | ✓ | sign in on the Players tab |
| Stremio (any app, web or TV) | ✓ | ✓ | ✓ | sign in on the Players tab |
| Jellyfin, Emby (any app, web or TV) | ✓ | ✓ | ✓ | sign in on the Players tab |

"One click" is the **Set up the player connection** button. When several players are open, the one playing a video
wins. More: [Players in detail](docs/how-it-works.md#players-in-detail).

## 🔒 Privacy

- Your status is put together on your computer. Only Discord, GitHub (updates, player logos) and the services you allow
  or sign in to are contacted.
- Only the **title**, never the file path, goes to the catalogs, each with its own switch.
- **Hide what I'm watching** shows just "Watching a video" or "Listening to music".
- MPC-HC's web interface has no password, and web pages you open can read it and control the player while it is on
  ([details](SECURITY.md#what-is-kept-and-what-to-know)).
- No analytics, no tracking.

Every address the program connects to: [SECURITY.md](SECURITY.md).

<details>
<summary>The Privacy tab</summary>
<br>
<img src="docs/images/window-privacy.jpg" width="380" alt="The Privacy tab: a switch for each online service">
</details>

## ❓ Help

**Nothing shows on Discord?**

1. The Discord desktop app (not the browser) is running, and not as administrator.
2. "Share my activity" is on ([where](#-getting-started)).
3. The status line at the top of the window says what is missing. **Help > Run a check** tells you more.

To report a problem, press **Copy diagnostics** on the **Help** tab and paste it into a
[new issue](https://github.com/CptPakundo/MPRP/issues/new/choose). To remove MPRP, see
[Uninstalling](docs/troubleshooting.md#where-are-my-settings-how-do-i-remove-it).

## 📚 Documentation

- [How it works](docs/how-it-works.md) and [All settings](docs/config.md)
- [Troubleshooting](docs/troubleshooting.md) and [Security](SECURITY.md)
- [Contributing](CONTRIBUTING.md) and [all docs](docs/README.md)

## 🙏 Credits

The idea and the approach come from [angeloanan/MPC-DiscordRPC](https://github.com/angeloanan/MPC-DiscordRPC); the
credit belongs to its author. Titles, covers and episode names come from TMDB, IMDb, Cinemeta, TVmaze, AniList, Kitsu,
Wikipedia and Bulbapedia ([notices](THIRD-PARTY-NOTICES.md)). MPRP is free software under the [MIT license](LICENSE),
with no warranty.
