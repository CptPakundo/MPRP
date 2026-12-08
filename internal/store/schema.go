// Package store keeps the settings file and describes the settings shown in the window.
package store

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/jsonx"
	"github.com/CptPakundo/MPRP/internal/jsre"
)

// Field is one setting shown in the window. type: bool | int | text | secret | choice | map ("name = value" per line) |
// sources (a switch per online service; the value is the list of services that are OFF) | lines (one entry per line,
// stored as a list) | fixes (Fix a match: a list of fixes, see core.MatchFix) | textlines (the custom text lines: an
// object of core.CustomLineKeys) | heading (a group title in the window; it has no key and no value)
type Field struct {
	Key     string            `json:"key"`
	Type    string            `json:"type"`
	Label   string            `json:"label"`
	Help    string            `json:"help,omitempty"`
	Options [][2]string       `json:"options,omitempty"`
	Min     *int              `json:"min,omitempty"`
	Max     *int              `json:"max,omitempty"`
	Sources []core.SourceInfo `json:"sources,omitempty"`
	// OS, when set, limits the field to these systems (runtime.GOOS; "linux" also stands for the other D-Bus systems).
	// Elsewhere the setting keeps its value but is not shown.
	OS []string `json:"-"`
	// Legacy keeps a setting that the window no longer shows: it is still validated and saved like the others.
	Legacy bool `json:"-"`
}

// Section groups fields in the window.
type Section struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Fields []Field `json:"fields"`
}

func ip(n int) *int { return &n }

// Sections is the settings window's layout. Adding a field here adds a control (and its validation).
var Sections = []Section{
	// Players: the players on this computer first, then the services followed through a sign-in.
	{ID: "players", Title: "Players", Fields: []Field{
		{Type: "heading", Label: "On this computer"}, // the window puts "Set up the player connection" under it
		{Key: "port", Type: "int", Label: "MPC-HC web interface port", Help: "MPC-BE and MPC-QT's web interfaces use it too. MPC-QT also works without one.", Min: ip(1), Max: ip(65535)},
		{Key: "mpvPipe", Type: "text", Label: "mpv connection name", Help: "Set up the player connection fills this in. Leave empty to not look for mpv."},
		{Key: "vlcPassword", Type: "secret", Label: "VLC web interface password", Help: "Set up the player connection fills this in. Leave empty to not look for VLC."},
		{Key: "vlcPort", Type: "int", Label: "VLC web interface port", Help: "VLC uses 8080 unless you changed it.", Min: ip(1), Max: ip(65535)},
		{Key: "kodiAddress", Type: "text", Label: "Kodi web server address", Help: "In Kodi: Settings > Services > Control > Allow remote control via HTTP, with a user name and password. 127.0.0.1:8080 is Kodi on this computer; a Kodi on another device has its own address."},
		{Key: "kodiUser", Type: "text", Label: "Kodi user name", Help: "As set in Kodi (kodi unless you changed it)."},
		{Key: "kodiPassword", Type: "secret", Label: "Kodi password", Help: "As set in Kodi. Leave empty to not look for Kodi."},
		{Key: "iinaPipe", Type: "text", Label: "IINA connection", Help: "The input-ipc-server path in IINA's mpv options (IINA Settings > Advanced). Set up the player connection adds it; IINA reads it when it next starts. Leave empty to not look for IINA.", OS: []string{"darwin"}},
		{Key: "mpris", Type: "bool", Label: "Find video players through MPRIS", Help: "Reads VLC, Celluloid, Haruna, SMPlayer, GNOME Videos, Clapper, mpv with mpv-mpris and other video players over D-Bus, with nothing to set up. Music players and web browsers are never shown.", OS: []string{"linux"}},
		{Type: "heading", Label: "Plex"},
		{Key: "plexAddress", Type: "text", Label: "Plex server address (optional)", Help: "Only needed when this computer cannot reach your server at the addresses plex.tv lists, for example http://192.168.1.20:32400. Leave empty to use those."},
		{Type: "heading", Label: "Stremio"},         // the window puts the sign-in under it
		{Type: "heading", Label: "Jellyfin / Emby"}, // the window puts the sign-in under it
	}},
	{ID: "look", Title: "Look", Fields: []Field{
		{Key: "activityType", Type: "choice", Label: "Style", Options: [][2]string{{"watching", "Watching (with progress bar)"}, {"playing", "Playing (classic timer)"}}},
		{Key: "titleAsName", Type: "bool", Label: "Show the title as the activity name", Help: `Shows "Watching <title>" instead of "Watching MPRP".`},
		// Discord names a stream after a Playing status only. Windows can tell when Discord shares the screen, so the
		// status changes by itself there; the other systems cannot, and offer all the time or never ("auto" is never
		// there, so the setting's default needs no second value).
		{Key: "streamTitle", Type: "choice", Label: "Show the title on my streams", OS: []string{"windows"},
			Options: [][2]string{{"auto", "While Discord shares my screen"}, {"always", "Always"}, {"off", "Never"}},
			Help:    `Discord names a stream after a Playing status only. While it shares your screen, yours reads "Playing <title>" (a timer, no progress bar) and viewers see "Streaming <title>".`},
		{Key: "streamTitle", Type: "choice", Label: "Show the title on my streams", OS: []string{"darwin", "linux"},
			Options: [][2]string{{"auto", "Never"}, {"always", "Always"}},
			Help:    `Discord names a stream after a Playing status only: "Playing <title>", with a timer and no progress bar. This system cannot tell when Discord shares your screen, so it is always or never.`},
		{Key: "textProgressBar", Type: "bool", Label: "Text progress bar while paused or streaming", Help: "Discord cannot freeze its own bar, and gives the Playing status on a stream none, so a ▰▰▱▱ bar is shown in text there."},
		{Key: "richInfo", Type: "bool", Label: "Genres, rating and director", Help: "Extra info line from the catalog match."},
		{Key: "linkButton", Type: "bool", Label: "Link to the title's page (IMDb, AniList, ...)", Help: `Adds "View on IMDb" style buttons (up to two) and makes the text lines, the cover and the player's logo clickable. Others can click them on your profile; Discord doesn't let you click your own.`},
		{Key: "letterboxdLink", Type: "bool", Label: "Link to Letterboxd when it has the title", Help: `The link opens the title's Letterboxd page instead of IMDb or another catalog. Asks letterboxd.com once per title.`},
		// the window shows the five custom lines under the choice while it is Custom (ui.js)
		{Key: "textLines", Type: "choice", Label: "Text lines", Help: "The two lines under the title.", Options: [][2]string{{"standard", "Standard"}, {"short", "Short"}, {"detailed", "Detailed"}, {"custom", "Custom"}}},
		{Key: "customLines", Type: "textlines", Label: "Custom lines"},
		{Key: "episodeInDetails", Type: "bool", Label: "Also show S01E02 in the title line", Help: "Discord already shows a season and episode badge."},
	}},
	{ID: "titles", Title: "Titles & art", Fields: []Field{
		{Key: "episodeTitles", Type: "bool", Label: "Look up episode titles"},
		{Key: "catalogTitle", Type: "bool", Label: "Use the catalog's spelling of titles", Help: "Restores punctuation that file names cannot contain, such as a colon in a title."},
		{Key: "animeTitles", Type: "choice", Label: "Anime titles", Options: [][2]string{{"auto", "Closest AniList name (auto)"}, {"english", "Always English"}, {"romaji", "Always romaji"}, {"file", "Keep the file's spelling"}}},
		{Key: "useFolderName", Type: "bool", Label: "Use the folder name when the file is just an episode number"},
		{Type: "heading", Label: "Fix a match"},
		// the window draws the list of fixes and the Fix this match dialog for it (ui.js)
		{Key: "matchFixes", Type: "fixes", Label: "Fix a match"},
		// the legacy form of Fix a match: not in the window any more, but still read and saved as before (a hand-made
		// config.json, the recorded store tests); the program reads them once into matchFixes (MigrateMatchFixes)
		{Key: "artworkAliases", Type: "map", Label: "Search under another name", Help: "One per line:  filename title = catalog title", Legacy: true},
		{Key: "artworkOverrides", Type: "map", Label: "Pin a cover image", Help: "One per line:  title = https://example.com/poster.jpg", Legacy: true},
		{Type: "heading", Label: "More"},
		{Key: "tmdbApiKey", Type: "secret", Label: "TMDB API key (optional)", Help: "Free at themoviedb.org/settings/api. Improves matches for some titles."},
		{Key: "folderEpisodeNumbers", Type: "bool", Label: "Number episodes by their place in the season folder", Help: "For files named with a running production code."},
	}},
	{ID: "privacy", Title: "Privacy", Fields: []Field{
		{Type: "heading", Label: "What other people see on Discord"},
		{Key: "hideTitle", Type: "bool", Label: "Hide what I'm watching", Help: "Shows only \"Watching a video\" with the progress bar. No title, cover or buttons, and nothing is looked up online."},
		{Key: "hideFiles", Type: "lines", Label: "Never show these files", Help: "One entry per line. A file is hidden when its path contains the entry (any case), for example a folder name such as Private. Use * and ? as wildcards, for example *.xyz. A hidden file shows no status at all and is not looked up. For Plex, Jellyfin and Emby it is also matched against the file's path on the server and the Plex library's name, so an entry such as Kids hides a whole library; for Stremio, against the title."},
		{Key: "pauseClearMinutes", Type: "int", Label: "Clear my status when paused for (minutes)", Help: "0 keeps it until you resume (default 30). It comes back when you play again.", Min: ip(0), Max: ip(1440)},
		{Type: "heading", Label: "What online services see"},
		{Key: "showArtwork", Type: "bool", Label: "Look up cover art and titles online", Help: "Turn off to stay completely offline: nothing about what you watch is sent anywhere."},
		{Key: "disabledSources", Type: "sources", Label: "Services that may see your titles", Help: "The title from the file name goes to these services to find covers and details. A service that is off is never contacted.", Sources: core.Sources},
	}},
	{ID: "advanced", Title: "Advanced", Fields: []Field{
		{Type: "heading", Label: "Discord"},
		{Key: "clientId", Type: "text", Label: "Discord application ID", Help: "Make your own at discord.com/developers/applications to change the name and artwork Discord shows."},
		{Key: "pollInterval", Type: "int", Label: "Check every (ms)", Min: ip(1000), Max: ip(60000)},
		{Type: "heading", Label: "Maintenance"}, // the window puts the settings folder and Restore defaults under it
	}},
}

// AllFields lists every field in window order.
func AllFields() []Field {
	var out []Field
	for _, s := range Sections {
		out = append(out, s.Fields...)
	}
	return out
}

// ShownOn reports whether the field belongs in the window on the system goos.
func (f Field) ShownOn(goos string) bool {
	if f.Legacy {
		return false
	}
	if len(f.OS) == 0 {
		return true
	}
	for _, o := range f.OS {
		if o == goos {
			return true
		}
	}
	return false
}

// SectionsFor is the window's layout on the system goos (fields of other systems left out).
func SectionsFor(goos string) []Section {
	out := make([]Section, 0, len(Sections))
	for _, s := range Sections {
		c := s
		c.Fields = nil
		for _, f := range s.Fields {
			if f.ShownOn(goos) {
				c.Fields = append(c.Fields, f)
			}
		}
		out = append(out, c)
	}
	return out
}

// ByKey finds a setting by its key (headings are labels, not settings, and are never found).
func ByKey(key string) (Field, bool) {
	for _, f := range AllFields() {
		if f.Key == key && f.Type != "heading" {
			return f, true
		}
	}
	return Field{}, false
}

// ValidationError is a problem with what the user typed (shown in the window).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// IsValidation lets the HTTP layer answer 400.
func (e *ValidationError) IsValidation() bool { return true }

// jsNumber is Number(v).
func jsNumber(v any) float64 {
	switch x := v.(type) {
	case nil:
		return 0
	case bool:
		if x {
			return 1
		}
		return 0
	case float64:
		return x
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0
		}
		low := strings.ToLower(s)
		switch {
		case strings.HasPrefix(low, "0x"), strings.HasPrefix(low, "0b"), strings.HasPrefix(low, "0o"):
			n, err := strconv.ParseInt(low, 0, 64)
			if err != nil {
				return math.NaN()
			}
			return float64(n)
		case s == "Infinity" || s == "+Infinity":
			return math.Inf(1)
		case s == "-Infinity":
			return math.Inf(-1)
		}
		if strings.ContainsAny(low, "nxp_") || strings.HasPrefix(low, "inf") || strings.HasPrefix(low, "+inf") || strings.HasPrefix(low, "-inf") {
			return math.NaN()
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return math.NaN()
		}
		return f
	}
	return math.NaN()
}

func jsString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case float64:
		return jsonx.NumStr(x)
	}
	return fmt.Sprint(v)
}

// limits for list settings (one entry per line)
const (
	maxLines   = 100
	maxLineLen = 300 // the same limit as maxLineChars in fixes.go (two names for one limit)
)

var (
	reClientID = jsre.MustCompile(`^\d{15,22}$`, "")
	reNewline  = jsre.MustCompile(`\r?\n`, "")
)

// jsTrim is String.prototype.trim.
func jsTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\v', '\f', '\r', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
			return true
		}
		return r >= 0x2000 && r <= 0x200a
	})
}

// hasControl reports a character below U+0020 or U+007F. Some text settings (the VLC password, the mpv and IINA
// connection names) are written into players' config files, where a line break would add lines of its own.
func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// Clean validates one value from the window and returns what is stored (bool, int, string or an ordered map).
func Clean(f Field, v any) (any, error) {
	switch f.Type {
	case "bool":
		if b, ok := v.(bool); ok {
			return b, nil
		}
		if s, ok := v.(string); ok {
			return s == "true", nil
		}
		if n, ok := v.(float64); ok {
			return n == 1, nil
		}
		return false, nil
	case "int":
		// an emptied box is not 0 (for pauseClearMinutes that would quietly mean "never clear")
		n := math.Floor(jsNumber(v) + 0.5)
		if isBlank(v) || math.IsNaN(n) || math.IsInf(n, 0) || n < float64(*f.Min) || n > float64(*f.Max) {
			return nil, &ValidationError{fmt.Sprintf("%s: enter a number from %d to %d", f.Label, *f.Min, *f.Max)}
		}
		return int(n), nil
	case "choice":
		if s, ok := v.(string); ok {
			for _, o := range f.Options {
				if o[0] == s {
					return s, nil
				}
			}
		}
		return nil, &ValidationError{f.Label + ": unknown choice"}
	case "text", "secret":
		s := jsTrim(jsString(v))
		if f.Key == "clientId" && !reClientID.Test(s) {
			return nil, &ValidationError{"Discord application ID must be a long number"}
		}
		if hasControl(s) {
			return nil, &ValidationError{f.Label + ": must not contain line breaks or other control characters"}
		}
		return s, nil
	case "lines":
		// one entry per line, from the window (a string or an array of strings): trimmed, without blanks or duplicates
		var items []string
		switch x := v.(type) {
		case nil:
		case string:
			items = reNewline.Split(x)
		case []any:
			for _, e := range x {
				s, ok := e.(string)
				if !ok {
					return nil, &ValidationError{f.Label + ": every entry must be text"}
				}
				items = append(items, s)
			}
		default:
			return nil, &ValidationError{f.Label + ": expected a list of lines"}
		}
		out := []any{}
		seen := map[string]bool{}
		for _, s := range items {
			s = jsTrim(s)
			if s == "" || seen[s] {
				continue
			}
			if hasControl(s) {
				return nil, &ValidationError{f.Label + ": entries must not contain control characters"}
			}
			if len([]rune(s)) > maxLineLen {
				return nil, &ValidationError{fmt.Sprintf("%s: an entry is longer than %d characters", f.Label, maxLineLen)}
			}
			seen[s] = true
			out = append(out, s)
		}
		if len(out) > maxLines {
			return nil, &ValidationError{fmt.Sprintf("%s: at most %d entries", f.Label, maxLines)}
		}
		return out, nil
	case "sources":
		// the list of services that are OFF, from the window (an array of ids); unknown ids are refused
		out := []any{}
		seen := map[string]bool{}
		if arr, ok := v.([]any); ok {
			for _, x := range arr {
				id, _ := x.(string)
				if !core.IsSourceID(id) {
					return nil, &ValidationError{f.Label + ": unknown service " + jsString(x)}
				}
				seen[id] = true
			}
		} else if v != nil {
			return nil, &ValidationError{f.Label + ": expected a list"}
		}
		for _, s := range core.Sources { // keep the catalog's order, without duplicates
			if seen[s.ID] {
				out = append(out, s.ID)
			}
		}
		return out, nil
	case "fixes":
		return cleanFixes(f, v)
	case "textlines":
		return cleanTextLines(f, v)
	case "map":
		out := jsonx.NewObj()
		var lines []string
		if s, ok := v.(string); ok {
			lines = reNewline.Split(s)
		}
		for _, line := range lines {
			i := strings.Index(line, "=")
			if i < 0 {
				if jsTrim(line) != "" {
					return nil, &ValidationError{fmt.Sprintf(`%s: "%s" needs an "=" in the middle`, f.Label, jsTrim(line))}
				}
				continue
			}
			k := jsre.ToLower(jsTrim(line[:i]))
			val := jsTrim(line[i+1:])
			if k != "" && val != "" {
				out.Set(k, val)
			}
		}
		return out, nil
	}
	return nil, &ValidationError{"bad field"}
}

// MapToText shows a map setting one "name = value" per line.
func MapToText(o *jsonx.Obj) string {
	if o == nil {
		return ""
	}
	parts := make([]string, 0, len(o.Keys))
	for _, k := range o.Keys {
		parts = append(parts, k+" = "+jsString(o.M[k]))
	}
	return strings.Join(parts, "\n")
}

// isBlank is an empty or all-space string, as an emptied number box sends.
func isBlank(v any) bool {
	s, ok := v.(string)
	return ok && jsTrim(s) == ""
}
