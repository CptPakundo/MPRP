// Package assets holds the files built into the program: the settings page (markup, style sheet and script) and the icon.
package assets

import _ "embed"

//go:embed ui.html
var UI string

// CSS is the page's style sheet, served as /ui.css (the page policy allows no inline ones).
//
//go:embed ui.css
var CSS string

// JS is the page's script, served as /ui.js: its four files joined in this order (one script, one scope: ui.js opens the
// closure the others run in, and ui-update.js closes it and starts the page). Only the joined text parses.
var JS = jsBase + jsFix + jsPanels + jsUpdate

//go:embed ui.js
var jsBase string

//go:embed ui-fix.js
var jsFix string

//go:embed ui-panels.js
var jsPanels string

//go:embed ui-update.js
var jsUpdate string

//go:embed icon.ico
var Icon []byte

// IconUpdate is the tray icon while an update waits: the same, with a red dot in its top right corner.
//
//go:embed icon-update.ico
var IconUpdate []byte

// Changelog is what changed in each version, newest first (shown in the window once after an update, and on demand).
//
//go:embed changelog.json
var Changelog string
