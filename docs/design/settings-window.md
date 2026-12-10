# The settings window's design

The settings window is a local web page (`internal/assets/ui.html`, `ui.css`, `ui.js`) in an app window of the system
browser, or in a WebKit window on macOS. It looks like a quiet system settings page, not a dashboard.

The reason is in [decisions.md](../decisions.md#the-window-and-the-tray). This page is the working description for anyone who
changes the page. Use the tokens `ui.css` defines in `:root` (light) and `@media (prefers-color-scheme: dark)`, and add none
without a reason.

## Principles
- **Neutral greys, one accent.** The accent (Discord's blurple) is for the primary button, the selected tab and row, focus
  rings and links. Nothing else is coloured except the three states (good, warn, bad) when they mean something.
- **No decoration.** No pills, capital-letter labels, coloured stripes, gradients or shadows on cards. The one shadow,
  `--shadow`, is for dialogs over a scrim.
- **One status block at the top** with the preview of the Discord card and the main control. Below it are settings in
  tabs: General, Players, Look, Titles & art, Privacy, Advanced, Help. A group is one card. The version and Quit sit in the footer.
- **Every setting is a row:** label and help on the left, the control on the right. Settings save as they change. Restore
  defaults is under Advanced > Maintenance and asks first.
- **Short help.** One short sentence. A longer one shows its first sentence and the rest behind **More** (`ui.js`). Rarely
  used actions go under Advanced > Maintenance.
- **One term per thing.** The window says "Show on Discord" and "status", never "presence". A setting has the same name in the
  window, `docs/config.md` and the README. A recorded store test pins the label "MPC-HC web interface port": change only its
  help text.
- **The main control is a button that says what it will do:** primary "Show on Discord", then plain "Stop showing".

## Tokens
| Token | Light | Dark | Use |
|---|---|---|---|
| `--bg`, `--surface`, `--surface-2` | #f3f3f3, #fbfbfb, #f0f0f0 | #202020, #2b2b2b, #262626 | page, cards, quiet blocks |
| `--control`, `-hover`, `-active` | #fff, #f6f6f6, #ececec | #353535, #3d3d3d, #313131 | buttons and inputs |
| `--stroke`, `--stroke-control`, `--stroke-strong` | #e5e5e5, #d1d1d1, #868686 | #3a3a3a, #484848, #9a9a9a | card borders, control borders, a switch's outline |
| `--text`, `--text-2`, `--text-3` | #1b1b1b, #5c5c5c, #8a8a8a | #f3f3f3, #c8c8c8, #8f8f8f | text, help text, hints |
| `--accent`, `-hover`, `-active` | #4752c4, #3f49b0, #37409c | #5865f2, #6571f3, #4c58d8 | primary button, selection |
| `--accent-text`, `--accent-soft` | #4752c4, 10 % accent | #a5acf8, 22 % accent | links, the selected row |
| `--good`, `--warn`, `--bad` | #0f7b3f, #8a5a00, #c42b2b | #6ccb8c, #f2c661, #ff9a9a | states; `--warn-bg`, `--bad-fill` back them |

- **Type:** Segoe UI Variable, then Segoe UI, then the system font. Three sizes: 12/16 px for help, hints and bar buttons;
  14/20 px for body and semibold group headings; 20/28 px for dialog titles. Code in Consolas.
- **Corners:** 4 px for controls (`--r-control`), 8 px for cards and dialogs (`--r-card`). Round only for dots and the switch.
- **Motion:** `--t-fast` 120 ms, `--t-move` 160 ms, `--ease` cubic-bezier(.2, 0, 0, 1). Nothing bounces.
- **Size:** 660 x 800 on Windows, 660 x 760 of page. Cards have 12 px vertical and 16 px horizontal padding, 8 px between them.

## Changing the window
- A new setting is a schema entry (`internal/store/schema.go`), not new markup: [A new setting](../development.md#a-new-setting).
- A script change needs the real page opened ([how](../development.md#running-the-program-safely)). The tests only prove the
  script parses and a few behaviours.
- Retake the README's screenshots only when the part of the window they show changed ([Screenshots](../maintaining.md#screenshots)).
