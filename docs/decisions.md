# Decisions

The product decisions behind MPRP, each with its reason, so that a change can be weighed against why things are as they are.

What the program leaves out is under [Not goals](roadmap.md#not-goals). Open questions are under
[Open decisions](roadmap.md#open-decisions-the-maintainers).

## Behaviour

- **MPC-HC comes first.** Anything new is added after it and must not change how it behaves.
  *Why:* people who use it with MPC-HC should never notice that other players arrived.
- **The default Discord application is the project's own**, named MPRP (2026-11-25, from 0.9.60). Installs that saved the
  upstream one move to it; one the user made stays.
  *Why:* every install depends on it, and the former one held no image the program uses.
- **Discord is contacted only once something plays.**
  *Why:* nothing to show means nothing to send.
- **The window's X quits; minimizing sends it to the tray** (2026-11-20). "Minimize to the tray" (Windows, on by default) can
  send it to the taskbar instead. macOS closes to the menu bar. Linux has no tray icon, so the X quits.
  *Why:* the X should do what it says.
- **Resting while Discord is closed has no setting.** No player is asked and the account watchers stop.
  *Why:* the status only reaches your profile through the Discord app, so a switch would do nothing.
- **The status clears after 30 minutes of pause** by default; adjustable, 0 is never.
  *Why:* a forgotten paused video should not show for hours, and a short break should not clear it.
- **Music shows as "Listening to"** with title, artist and album from the file's own tags or the server (Plex, Jellyfin,
  Emby), else the file name. It is never looked up or counted (2026-12-10).
  *Why:* the catalogs are for films and shows, and the tags are already there.
- **Many catalogs, on purpose,** each with its own switch. A catalog is removed only when it stops answering for good.
  *Why:* no single catalog has every title, and a slow service must not leave a title without a cover.
  Jikan (MyAnimeList) is gone, because its public API closed on 2026-10-01.
- **The title shows on a stream by itself** (2026-11-11). While Discord shares the screen the status is sent as "Playing
  <title>", otherwise as Watching. macOS and Linux cannot tell, so they choose always or never.
  *Why:* a switch to remember before every stream is friction. [Research](research/discord-rich-presence.md).
  - **Not two statuses at once** (tried on a real stream, 2026-11-21).
    *Why:* Discord shows one card per application, with Playing before Watching, so a second status hides the Watching one.
  - **Which of two Playing statuses names the stream is left to Discord.**
    *Why:* nothing public documents its choice.
- **One missed answer is not a closed player** (2026-11-11). A check with no answer is repeated a second later before the
  status is taken down.
  *Why:* a player on a slow disk misses an answer now and then, and the status should not flicker.
- **Blu-ray and DVD files are named by themselves** (2026-11-25, on by default).
  *Why:* a disc's files are named by number, so without it a disc showed a number and no cover.
- **Fix a match** can fix one file or every file, with an episode offset and an opt-in report (2026-11-25;
  [how](how-it-works.md#fixing-a-match)).
  *Why:* a fix should be as wide as the mistake, and the program still sends nothing by itself.
- **Text lines are choices plus Custom** (2026-11-25; [how](config.md#textlines)).
  *Why:* most people want another look, not a language.
- **Update notices come on every system** (2026-11-25).
  *Why:* an update that installs itself should say so everywhere.
- **A status cleared after a long pause comes back only through the player** (resume, seek, another file).
  *Why:* the user left it cleared, and Discord restarts for every update of its own.
- **Discord's refusals hold for one title.** A refused title gets the simpler form; the next is tried in full.
  *Why:* a refusal can be about one title's text, and must not cost every later title its look.
- **New behaviour for existing users is off by default** unless decided otherwise.
  *Why:* an update should not surprise anyone.

## The window and the tray

- **The window looks like a quiet settings page** (2026-11-21): neutral greys, Discord's blurple as the one accent, every
  setting a row. The main control is a button: "Show on Discord", then "Stop showing".
  *Why:* the earlier look read as generated, and a button says what it will do where a switch hides it.
- **Starting with Windows goes to the tray.** Opening the program by hand shows the window, unless "Show this window when I
  open the app" is off. The very first start always shows it, with a welcome card.
  *Why:* a start at sign-in should be silent, and opening it yourself means you want to see it.
- **Settings save as they change.** Restore defaults asks first.
  *Why:* no Save button to forget, and only the action that loses settings needs a confirmation.
- **Opening the settings again brings the open window to the front** on Windows. On Linux, and on a macOS build without the
  native window, a second window opens.
  *Why:* two windows each keep their own copy of the values.
- **The window closes the instant the program quits**, and leaves no browser processes behind.
  *Why:* a settings page that outlives its program only confuses.
- **"Start with Windows" follows Windows' own switch.** An entry turned off in Task Manager shows as off, and only the
  window turns it back on.
  *Why:* the user's choice in Windows is a choice.
- **The window is opened with a one-time code**, not the key that guards the local API.
  *Why:* other users of the computer can read a browser's command line while it runs.
- **On macOS the program lives in the menu bar and has a settings window of its own**, never in a browser.
  *Why:* a browser window behaved badly for a tester.
- **Updates install themselves by default** (2026-10-18; Windows and Linux), at the next quiet moment, with one switch to
  turn it off.
  *Why:* users on old versions miss fixes, and every update is checksummed.
- **The old copy stays until the new one has come up** (2026-11-11), and puts itself back if it has not. That version is
  not installed again by itself.
  *Why:* a version that does not start must not leave anyone without the program.
- **A found update asks in the open window** (2026-11-11), once per version. With no window it installs itself and shows a
  notification.
  *Why:* whoever has the window open can decide on the spot.

## Privacy

- **Copy diagnostics keeps titles and file names** and leaves out folder paths, web address details, server names, sign-ins,
  keys and the Never show list.
  *Why:* a wrong title can only be traced from the name it was read from.
- **Stats are counts and times only, on your computer.**
  *Why:* a history of titles is what a privacy-minded user does not want stored.
- **On Windows, sign-ins are encrypted with the per-user DPAPI** (2026-11-25). A copied config cannot be read, so the
  sign-ins ask to be made again. macOS and Linux keep plain text; the system key store was not chosen.
  *Why:* it protects a copied `config.json` for one standard-library call, with no new window or password.
- **Secrets typed in the window stay plain text:** `vlcPassword`, `kodiPassword`, `tmdbApiKey` (2026-11-25).
  *Why:* the window shows them back, VLC and Kodi keep the same passwords as plain text, and the frozen store data holds
  `tmdbApiKey` as typed.
- **The cover cache forgets a title 90 days after it was last played.**
  *Why:* it must not turn into a list of everything ever watched.
- **Every online service can be switched off**, and one switch turns all lookups off.
  *Why:* each lookup sends a title somewhere, and the user decides where.

## Code

- **Standard library only, including the Windows plumbing** (reaffirmed 2026-10-25): `syscall`, not `golang.org/x/sys/windows`.
  *Why:* the README promises it, and the Windows smoke test runs that code every time. Ask again only if it grows materially.

## Releases

- **The program is called MPRP, "Media Player Rich Presence"** (2026-11-25), renamed from MPCvibedRPC, everywhere: program,
  repository, release files, data folder, run-at-login entry and `MPRP_*` variables.
  - An install from before moves its data folder and run-at-login entry at its first normal start.
  - Releases also publish files under the former names, so old copies find them. The maintainer
    decides when that ends; what to delete then is in `tools/ci/former-names.txt`.
  - Such a copy then renames its own program file to the new name. Shortcuts to the old name need making again.
  - Going back to a version from before the rename starts with default settings and signed out.

  *Why:* the program long serves more than the MPC family, and the maintainer wanted the name to apply to everything.
- **Versions are three-part and stay 0.9.x until 1.0.**
  *Why:* the updater compares three numbers, so a fix takes the next number.
- **The README shows GitHub's own download count** (2026-10-25); the project keeps none of its own (2026-12-10) and the
  program reports nothing.
  *Why:* GitHub's badge is enough, and a number of our own is not worth the code.
- **Downloads are linked from the README, with no download page.**
  *Why:* a README cannot pick the visitor's system, and a separate page was not wanted.
- **Releases are bundles** (2026-11-11). Only a fix for something broken, or a security fix, ships alone.
  *Why:* every release takes checks and a restart of each install, and three versions in one evening showed small ones are
  not worth it.
- **The release text is the changelog** (2026-10-24): the GitHub release body is the newest changelog entry (`tools/relnotes`),
  plus a hand-written block only when needed, such as a security note.
  *Why:* the same facts were written twice, in two wordings.
- **macOS and the live tests run weekly and before a release** (2026-12-10); a pull request runs Linux and Windows.
  *Why:* they are slow, fail mostly because a machine or download did not come, and need only be true at a release.
- **Building and releasing never wait for a person to press a button** (2026-12-10). `retry.yml` restarts failed jobs up to
  five times, a release run's too, and the go-ahead for a release covers that.
  *Why:* GitHub has run out of Macs for hours at a time.
- **A release stays a draft until it checks out:** files, checksums, build records, a byte-for-byte rebuild from the tag, and
  a real self-update from the release before.
  *Why:* nobody's updater should see a broken release.
- **Releases are immutable** (since 2026-12-09; a repository setting). A public release's tag and files never change, and it
  cannot be deleted and retagged.
  *Why:* what an install downloaded stays what it was. A defect means a new version; a draft can still be redone.
- **The macOS minimum is macOS 13.**
  *Why:* the Go version in use needs it, and so does Discord.
- **Not code-signed for now.** The plan is SignPath Foundation's free signing for open-source projects once the project
  qualifies.
  *Why:* a certificate names a person or company, none is wanted, and the release checks already let anyone verify a download.
- **Made with AI, and said so once**, near the top of the README ([how](ai.md)).
  *Why:* honest, without a disclaimer on every page.
