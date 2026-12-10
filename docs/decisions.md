# Decisions

The product decisions behind the program, each with its reason, so that a change can be weighed against why things
are the way they are. What the program deliberately leaves out is under [Not goals](roadmap.md#not-goals) in the
roadmap; open questions are its [Open decisions](roadmap.md#open-decisions-the-maintainers).

## Behaviour
- **MPC-HC comes first.** It is the player the program was made for: anything new is added after it and must not
  change how it behaves. *Why:* the people who use it with MPC-HC should never notice that other players arrived.
- **The default Discord application is the project's own** (2026-11-25, from 0.9.60), named MPRP. An install that
  saved the former default (the upstream project's "Media Player Classic") moves to it; an application the user made
  stays. *Why:* every install depends on it, and the former one was not the project's to keep; it named only MPC and
  held no image the program uses, so nothing on the card is lost.
- **Discord is only contacted once something plays** ("Discord on standby" until then). *Why:* nothing to show means
  nothing to send, and an idle program should not hold a connection.
- **The window's X quits the program; minimizing sends it to the tray** (2026-11-20, from a user's wish).
  **Minimize to the tray** (Windows, on by default) can send it to the taskbar instead. On macOS the window still
  closes to the menu bar (it has no tray to fall back on, so the menu bar app keeps running); on Linux, which has no tray
  icon, the X quits like on Windows. *Why:* the X should do what it says; the tray stays one click away for those who want the
  program out of sight.
- **Resting while Discord is closed has no setting.** With Discord closed (and the window closed), no player is asked
  and the account watchers stop. *Why:* the status only reaches your profile through the Discord app, so following
  players without it would do nothing; a switch for it would be meaningless.
- **The status clears itself after 30 minutes of pause** by default (adjustable, 0 = never). *Why:* a forgotten paused
  video should not show for hours, while a short break should not make it vanish.
- **Music is shown as "Listening to"** with its title, artist and album from the file's own tags, else its file name; still
  never looked up and not counted (2026-12-10). *Why:* the catalogs are for films and shows, and sending song names to
  them would be wrong answers and needless data; the file's own tags are already on this computer, so they cost nothing
  and need no lookup.
- **Many catalogs, on purpose.** Titles are looked up in several services (TMDB with your key, IMDb, Cinemeta,
  TVmaze, AniList, Kitsu, Wikipedia, Bulbapedia), each with its own switch. *Why:* every show, film, special or the
  like should be found, and no single catalog has them all; a slow or closed service must not leave a title without
  its cover. A catalog is only removed when it stops answering for good.
- **The title is shown on a stream by itself** (2026-11-11). Discord names a screen share after the streamer's
  *Playing* status and no other kind, so while Discord shares the screen the status is sent as "Playing <title>", and
  as the usual Watching status the rest of the time. On Windows the program tells that from the threads Discord's app
  runs while it shares, and from Windows' record of screen captures where that can be read; where it cannot tell
  (macOS, Linux) the choice is always or never. *Why:* a switch to remember before every stream is friction, and the
  Watching status with its progress bar is what belongs on a profile. It is on by default because it changes nothing
  until a stream starts.
  What each field of the status shows on a card, and what the program sends, is in
  [Discord Rich Presence: what the card can show](research/discord-rich-presence.md).
  - **Not two statuses at once** (tried on a real stream, 2026-11-21, and not kept). *Why:* Discord shows one card per
    application and lists Playing before Watching, so a second, Playing status from the same application hides the
    Watching one; a second registered application would put three cards on the profile (the stream, Playing and
    Watching).
  - **Which of two Playing statuses names the stream is left to Discord.** When a game or an emulator also has one,
    Discord may name the stream after it. *Why:* nothing public documents Discord's choice, and nothing the program
    could set is known to change it.
- **One missed answer is not a closed player** (2026-11-11). While a status is up, a check in which no player
  answers is repeated a second later before the status is taken down. *Why:* a player that loads a file or seeks on
  a slow disk misses an answer now and then, and the status should not flicker for it; a second is a small price.
- **Blu-ray and DVD files are named by themselves** (2026-11-25: on by default). *Why:* a disc's files are
  named by number, so without it a disc showed a number and no cover; the folder, the disc's own title or its label
  says what it is, with nothing to set.
- **Fix a match offers a file-only fix, other catalogs' covers, an episode offset and an opt-in report** (2026-11-25;
  [design](how-it-works.md#fixing-a-match)). A fix applies to every file read as a title or only to one file; the
  cover step offers covers from the other enabled catalogs; a season and episode offset belongs to each fix; "Tell the
  project" prepares an editable report the user posts themselves. *Why:* a fix should be able to be exactly as wide as
  the mistake, and the program still sends nothing by itself.
- **Text lines: choices plus Custom, with a film's cover text** (2026-11-25; [design](config.md#textlines)).
  Standard, Short, Detailed and Custom; `[ ]` sections and dropped separators for missing values; today's marks on
  values. An episode's cover text stays fixed because it makes Discord's S1E2 badge. *Why:* most people want another
  look, not a language, and Standard stays today's code.
- **Update notices on every system** (2026-11-25). The notices Windows shows (an update installed itself, an update
  failed and was rolled back, an update is available) come to Linux and macOS too, on as on Windows. *Why:* an update
  that installs itself should say so on every system, not only on Windows.
- **A status cleared after a long pause comes back only through the player** (resume, seek, another file), not when
  Discord restarts, a setting changes or a cover arrives late. *Why:* the user left it cleared; Discord restarts for every update of
  its own.
- **Discord's refusals hold for one title.** A title Discord refuses as a Watching status, or with its links, gets
  the simpler form; the next title is tried in full again. *Why:* a refusal can be about one title's text or
  address, and must not cost every later title its look.
- **New behaviour that changes things for existing users is off by default** unless decided otherwise. *Why:* an update
  should not surprise anyone.

## The window and the tray
- **The window looks like a quiet settings page** (2026-11-21, after two independent design reviews): neutral
  greys with Discord's blurple as the one accent, three text sizes and two corner roundings, every setting a row with
  its control on the right, one status block with the preview at the top, and the version and Quit in the footer. The
  main control stays a button: "Show on Discord" in the accent colour, a plain "Stop showing" while it shows. *Why:*
  the earlier look read as generated (tinted greys, one colour on everything, pills, many sizes); a button says in
  words what it will do, where a switch hides it.
- **Starting with Windows goes straight to the tray**; opening the program by hand shows the window (unless "Show this
  window when I open the app" is off); the very first start always shows it with a welcome card. *Why:* a start at
  sign-in should be silent, and opening it yourself means you want to see it.
- **Settings save as they change**; Restore defaults asks first. *Why:* no Save button to forget, and only the one
  action that loses settings needs a confirmation.
- **Opening the settings while they are open brings that window to the front** (Windows; also from the tray and
  from starting the program a second time) instead of opening another. On Linux, and on a macOS build without the
  native window, a second window still opens. *Why:* two windows each keep their own copy of the values, and a change
  in one does not show in the other.
- **The window closes the instant the program quits**, and quitting leaves no browser processes behind. *Why:* a
  settings page that outlives its program only confuses.
- **"Start with Windows" follows Windows' own switch too.** An entry turned off in Task Manager > Startup apps shows
  as off, and only turning the setting on in the window turns it back on; the program's own refresh of the entry at
  each start never does. *Why:* the user's choice in Windows is a choice.
- **The window is opened with a one-time code**, not with the key that guards the local API. *Why:* a browser's
  command line can be read by other users of the same computer for as long as it runs; a code is spent by the
  browser's first request.
- **On macOS the program lives in the menu bar and shows its settings in a window of its own**, never in a browser.
  *Why:* a browser window behaved badly for a tester, and a menu bar app is what a Mac user expects.
- **Updates install themselves by default** (2026-10-18; Windows and Linux): checks every six hours, and a found
  update is installed at the next quiet moment (nothing playing, no settings window open), then a notice says so once.
  The tray and menu bar icon show a red dot while an update waits. One switch turns it off. *Why:* users on old
  versions miss fixes; a restart while nothing plays interrupts nobody, and every update is checksummed. The copy that
  installed an update stays until the new version has come up, and puts the old one back if it has not (2026-11-11):
  a version that does not start must not leave anyone without the program, and is not installed by itself again.
- **A found update asks in the open window** (2026-11-11): what is new, Update now or Not now, once for each version;
  the check goes out as the program starts. With no window open nothing is asked: the update installs itself as
  above, though never in the first ten seconds after the start. *Why:* a line at the top and a button on a tab were
  easy to miss; whoever has the window open can decide on the spot, and a program that has only just started cannot
  know yet whether something plays or a window is about to open. No popup of its own opens without a window
  (2026-11-25): every system shows a notification instead (an update is available, or one installed itself).

## Privacy
- **Copy diagnostics keeps titles and file names**, and leaves out folder paths, web address details, server names,
  sign-ins, keys and the Never show list. *Why:* a wrong title can only be traced back to the name it was read from;
  everything else that could name a person stays out.
- **Stats are counts and times only, on your computer.** *Why:* a history of titles is exactly what a privacy-minded
  user does not want stored, and nothing about it is ever sent.
- **Sign-ins are encrypted with Windows' own per-user encryption (DPAPI) on Windows** (2026-11-25). A config copied to
  another user or computer cannot be read, so those sign-ins ask to be made again. macOS and Linux keep plain text;
  the full system key store was not chosen. *Why:* it protects a copied or backed-up `config.json` for the price of
  one standard-library call, with no new window or password.
- **The secrets typed in the window stay plain text** (`vlcPassword`, `kodiPassword`, `tmdbApiKey`; 2026-11-25). *Why:*
  the user types them and the window shows them back; VLC and Kodi keep the same passwords as plain text in their own
  settings; only the sign-ins, which the user never sees, are worth taking from a copied file; and the recorded store
  reference data (frozen) holds `tmdbApiKey` as typed.
- **The cover cache forgets a title 90 days after it was last played.** *Why:* the cache speeds up lookups, but it
  must not turn into a list of everything ever watched.
- **Every online service can be switched off**, and one switch turns all lookups off. *Why:* each lookup
  sends a title somewhere; the user decides where.

## Code
- **Standard library only, including the Windows plumbing** (reaffirmed 2026-10-25). The tray, window, registry and
  process code in `internal/winsys`, `internal/autostart` and `internal/playersetup` is written against Go's
  `syscall` package by hand rather than the Go team's
  `golang.org/x/sys/windows`. *Why:* "standard library only" is a promise the README makes, and the hand-written code
  was reviewed in an AI-run code audit (layouts, handles, bounds) and is exercised by the Windows smoke test on every run. The question
  comes back only if that code has to grow materially.

## Releases
- **The program is called MPRP, "Media Player Rich Presence"** (2026-11-25; it was called MPCvibedRPC before). The
  rename covers everything: the program, the repository and Go module, the release files, the data folder, the
  run-at-login entry, the window's identity and the environment variables (`MPRP_*`). An install from before carries
  over by itself at its first normal start: its data folder and run-at-login entry are moved to the new name (a start
  switched off in Task Manager stays off; after an in-app update from the former version the folder moves at the
  next start), and every release also publishes its program files under the former names, so copies that update
  themselves find them, until the maintainer drops those names (`tools/ci/former-names.txt`; the release page labels
  them). Such a copy then renames its own program file to the new release name (`MPCvibedRPC.exe` to `MPRP.exe`, the
  Linux files alike; never a file with any other name, never the macOS app) and points its run-at-login entry at it;
  shortcuts made to the old name need making again. Going back to a version
  from before the rename starts it with default settings and signed out: the data stays in the new folder, and the
  next update to a current version uses it again. The upstream credit and MPC-HC's own names are unchanged. *Why:*
  the program long since serves many players and services, not only the MPC family; the new name says what it is, and the maintainer wanted it to apply to everything.
- **Versions are three-part, and stay 0.9.x until 1.0.** *Why:* the updater compares three numbers, so a fix takes the next number.
- **The README shows GitHub's own download count** (2026-10-25), and the project keeps none of its own (2026-12-10). The
  program itself never reports anything. *Why:* the badge every repository shows is GitHub's, and a number of its own is
  worth neither explaining on the front page nor the code to keep it.
- **Downloads are linked from the README, with no download page of its own.** *Why:* a README cannot run scripts, so
  it cannot pick the visitor's system for them, and a separate page was not wanted.
- **Releases are bundles** (2026-11-11): a version collects several changes; only a fix for something broken, or a
  security fix, ships alone and at once. *Why:* every release takes checks, attention and a restart of each install,
  and three versions in one evening showed that single small improvements are not worth that.
- **The release text is the changelog** (2026-10-24): the GitHub release's body is rendered from the in-app changelog's
  newest entry (`tools/relnotes`), plus a hand-written block only when a release needs one (a security note). *Why:*
  the same facts were written twice, in two wordings, for every release, and nothing checked that the second text was
  for the right version.
- **Live tests and macOS weekly and before a release** (2026-12-10): a pull request runs the tests, the builds and the
  smoke tests on Linux and Windows; macOS, the real players and the real media servers run every Monday and for every
  push to a release branch (`weekly.yml`). *Why:* they are slow, fail most often because a machine or a download did
  not come, and need only be true when something is released.
- **Building and releasing never wait for a person to press a button** (2026-12-10): `retry.yml` starts the failed jobs
  of every run again, up to five times over about ten hours, a release run's too. The maintainer's go-ahead for a
  release covers that. *Why:* GitHub has run out of Macs for hours at a time, and each time somebody had to notice.
- **A release stays a draft until it checks out**: its files, checksums, build records, a rebuild from the tag that
  must match byte for byte, and then a real self-update from the release before. *Why:* nobody's updater should ever
  see a broken release.
- **Releases are immutable** (on since 2026-12-09, a repository setting): once a release is public, its tag and files can never change, and it cannot be deleted and retagged. *Why:* what an install downloaded and checked stays what it was; a defect in a public release means a new version (a draft can still be deleted and redone).
- **The macOS minimum is macOS 13.** *Why:* the Go version the program is built with needs it, and so does Discord.
- **Not code-signed for now.** A code-signing certificate names a person or company; the plan is SignPath
  Foundation's free signing for open-source projects once the project qualifies. *Why:* a personal signature is not
  wanted, and the release checks above already let anyone verify a download.
- **Made with AI, and said so once**, near the top of the README (more in [how AI was used](ai.md)). *Why:* honest,
  without a disclaimer on every page.
