# How AI was used

MPRP is AI-generated ("vibe coded"). This page says what that means here, so you can judge it for yourself.

## Who did what
- **The AI** (Claude, by Anthropic) wrote the code, tests, CI workflows and documentation, ran the tests and read the CI results.
- **The maintainer** gives the direction, makes the [product decisions](decisions.md), tries the results on their own
  computer and approves every release. They do not present the code as their own.
- The idea comes from [angeloanan/MPC-DiscordRPC](https://github.com/angeloanan/MPC-DiscordRPC) (MIT).

## How the work is checked
Nobody reads every line by hand, so the checks have to be real.
- **Every change:** unit tests for each package with logic, and engine tests against a fake Discord and fake players, on
  Windows and Linux. A code analyser and a vulnerability check run too. One engine test runs random orders of events and
  checks that Discord ends up showing what it should.
- **Every week and before every release:** the same on macOS, and live tests against the newest real players (mpv, VLC,
  Celluloid, IINA), media servers (Plex, Jellyfin, Emby) and catalog services. Each is started fresh on a throwaway runner
  with made-up test videos.
- **A release's Windows and Linux files** are rebuilt from its tag on a second runner and must match byte
  for byte. A real self-update from the
  previous release is tried before it goes public.
- **Every change is explained** with what was tested for real, what only against fakes, and what not at all.

## Working with AI agents on it
What has held up with AI agents, in any tool or model.
- **One agent decides, others carry out.** Design, triage, coupled edits and every final check stay with the agent or person
  in charge. A written checklist (a release, reading CI logs, edits from a list), a read-only audit with a fixed report
  format, and fixes on separate files in separate worktrees can go to helpers on a cheaper model.
- **A brief is the helper's only context.** State the goal, what is ruled out, the files, what done looks like and the
  report's shape. Check every claim before it goes in: a helper builds on a guess as if it were fact. Tell it to source
  shared scripts it calls (`tools/ci/lib.sh`).
- **Findings are claims, not facts.** Check each against the intent and the tests before fixing. In one audit, three
  plausible fixes were wrong: one broke the frozen golden data, one contradicted a pinned behaviour, one would have hidden
  most Stremio playback.
- **Read the evidence, not the summary.** A report can misname a cause or claim a fix that did not land. The logs, the diff
  and `git show` settle it.
- **Audit the merged result against the whole project.** A change on one file once broke the setup button through a shared
  helper, and only the Windows smoke test caught it.
- **Refactors by agents remove copies but rarely shrink the code.** Say the gain is readability, not size.
- **Structure follows cohesion, not size.** Keep together what changes together, and split a file only when it holds two
  things a reader looks for by name.
- **Independent reviews help most when they have not seen the reasoning.** Give a reviewer the code and the docs, not the
  conclusion. Two reviews with different briefs found different problems.

## What that does not cover
- The program has not had a security audit ([SECURITY.md](../SECURITY.md)).
- macOS and Linux are mostly tested on CI runners, not real desktops. Stremio has only been tested against fakes built from
  its source.
- AI-written code can be wrong in ways tests do not catch. If you find such a case, please
  [open an issue](https://github.com/CptPakundo/MPRP/issues/new/choose).
