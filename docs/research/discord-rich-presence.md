# Discord Rich Presence: what the card can show and what MPRP sends

Written 2026-11-21, checked against the code on 2026-11-25. Sources: Discord's public developer documentation, what was seen
on real profiles and streams, and this repository. Nothing comes from Discord's own application code.

The decisions that follow are in [decisions.md](../decisions.md#behaviour). The outside facts to watch are in the roadmap's
[watch list](../roadmap.md#watch-list).

Evidence tags: **[doc]** in Discord's documentation, **[observed]** seen on a real profile, card or stream, **[repo]** read in
this repository, **unconfirmed** not tried.

Documentation read 2026-11-25:
- D1 <https://docs.discord.com/developers/events/gateway-events> (the Activity object)
- D2 <https://docs.discord.com/developers/rich-presence/using-with-the-embedded-app-sdk>
- D3 <https://docs.discord.com/developers/topics/rpc> (SET_ACTIVITY)
- D4 <https://docs.discord.com/developers/change-log>

## What was observed
- **An image key the application does not hold is dropped, and the update still succeeds.** The default application holds
  only `default`, `pause_small`, `play_small`, `stop_small` and `mpcbe_logo` (its asset list is public; checked 2026-11-21),
  so `mpc-hc` showed no image. That is why the player logos are sent as external addresses. **[observed]**
- **A screen share is named after the streamer's first *Playing* activity,** never a Watching one. **[observed]**
- **A profile shows one card per application, Playing before Watching.** **[observed]**
- **A Playing status has one timestamp that counts:** an end alone shows time left, a start alone shows elapsed time. **[observed]**
- **Only start and end together make a progress bar** (Watching and Listening). **[observed]** The documentation agrees [doc D1].
- **Your own buttons are not shown to you,** only to others. Widely reported, not retried. Unconfirmed.

## Field table
Fields as Discord documents them [doc D1, D3], and what the program sends **[repo]**. The documentation gives no length limits
for names, texts, timestamps, images or the party. The 128-character cut on texts (padded to at least 2) is the program's own.

| Field | Documented | What the program sends |
|---|---|---|
| `type` | Playing (0), Listening (2), Watching (3), Competing (5) [doc D3] | 3, or 0 (Playing; left out of the payload) |
| `name` | string | the title, only with "title as the name" or the stream form |
| `details`, `state` | strings | the episode or movie line and the season or info line; the file name in the basic form; progress text while paused or in the stream form |
| `details_url`, `state_url` | strings [doc D1] | the title's catalog page |
| `timestamps.start`, `.end` | Unix milliseconds; both give a time bar for Listening and Watching [doc D1] | Watching: both while playing, none while paused. Playing: the end with `showRemainingTime`, else the start |
| `assets.large_image`, `.small_image` | an asset key or an external image address [doc D2] | the cover address (left out over 300 characters), else an asset key; the player's logo address |
| `assets.large_text`, `.small_text` | strings | "Season n, Episode m" or the title (year); the player's name |
| `assets.large_url`, `.small_url` | strings [doc D1] | the catalog page; the player's site (`core.PlayerSite`) |
| `assets.invite_cover_image` | string [doc D1] | no |
| `buttons` | at most 2; label 1-32 characters, URL 1-512 characters; a bot sees only the labels [doc D1] | up to 2: "View on <site>" and a second page of the title (label cut to 32, http or https) |
| `party` | `id`, and `size` as two integers [doc D1] | no |
| `secrets` | join, spectate and match secrets [doc D1] | no |
| `instance` | boolean [doc D1] | always `false` |
| `status_display_type` | 0 name, 1 state, 2 details [doc D1] | Watching: 0 (title in the name) or 2 (title in the details). Playing: not sent |
| `emoji`, `flags`, `url`, `application_id`, `created_at` | in the Activity object [doc D1]; not set through SET_ACTIVITY | no |

- **Update rate:** "Clients may only update their game status 5 times per 20 seconds" [doc D1]. The engine collapses bursts and
  the latest state wins **[repo]**, so a seek or pause within a burst may show up to 20 seconds late (unconfirmed).
- **External images:** an address may replace an asset key [doc D2]. The program keeps cover addresses under 300 characters.
  When Discord refuses a status it falls back, in order, to no links, no button, then the basic form (`sendActivity`)
  **[repo]**. Whether one over-long address makes Discord refuse the whole status is unconfirmed. The guard exists so it never matters.

## What the program does because of this
1. **Player logos** are external https addresses (`docs/players`, `core.PlayerIcon`), so no asset upload is needed. Their
   addresses never change ([the rule](../../CONTRIBUTING.md#ground-rules)).
2. **Both buttons.** The second is another page of the title (`core.SecondLink`). A refusal falls back to the chain above.
3. **`small_url`.** The logo opens the player's site. The `WithoutLinks` fallback drops it with the other links.
4. **The 300-character guard** on cover addresses (`core/activity.go`).
5. **A text progress bar on the stream form,** because a Playing status has none of its own.

## Ideas not done
All unconfirmed until tried.
- Moving "Season n, Episode m" into `state` for Watching, if a real card shows the state line there (Q1).
- Sending `status_display_type` for Playing. It would only change the member-list text and the look for existing users, so it
  would be opt-in (Q4).
- Using `party` for "episode n of m", once Q3 shows what it does.
- Avoid `secrets` (they create join UI), `instance`, `emoji` and the Streaming type, which SET_ACTIVITY does not allow [doc D3].

## Open questions only a real Discord test settles
Test with an account in a private server and a [throwaway copy](../development.md#running-the-program-safely).

- **Q1** Does a Watching card show `state` under `details`, and is `large_text` visible except as hover text?
- **Q2** Does an external https `small_image` (the player logos) render on the Playing card in the popout and full profile?
- **Q3** Playing with a `party`: does it change or hide the state line, and is "(n of m)" shown anywhere?
- **Q4** Does `status_display_type` work for Playing, and what does the member list show with 1 and 2?
- **Q5** How long can `details` and `state` be before they are cut, in the popout and the full profile?
- **Q6** Is a 2:3 poster letter-boxed or cropped in the image box?
- **Q7** Do `details_url`, `state_url`, `large_url` and `small_url` work on both kinds of status in the popout?
- **Q8** When Discord cannot fetch an external image, is it dropped quietly and tried again on the next update?
- **Q9** How do Watching cards, buttons and links look on mobile?
- **Q10** Do two buttons render in the popout as well as the full profile?
- **Q11** Does one cover address over 300 characters make Discord refuse the whole status?
