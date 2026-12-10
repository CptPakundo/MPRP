// Package store keeps the settings file and describes the settings shown in the window.
package store

import (
	"github.com/CptPakundo/MPRP/internal/core"
)

// Kind is what a Field holds and how the window draws it (ui.js switches on the same names). Clean validates each
// kind in a function of its own (clean.go).
type Kind string

// The kinds of Field. A KindInt field needs Min and Max.
const (
	KindBool      Kind = "bool"
	KindInt       Kind = "int"
	KindText      Kind = "text"
	KindSecret    Kind = "secret"    // text the window hides (passwords and keys)
	KindChoice    Kind = "choice"    // one of Options
	KindMap       Kind = "map"       // "name = value" per line
	KindSources   Kind = "sources"   // a switch per online service; the value is the list of services that are OFF
	KindLines     Kind = "lines"     // one entry per line, stored as a list
	KindFixes     Kind = "fixes"     // Fix a match: a list of fixes (core.MatchFix)
	KindTextLines Kind = "textlines" // the custom text lines: an object of core.CustomLineKeys
	KindHeading   Kind = "heading"   // a group title in the window: no key, no value
	KindFold      Kind = "fold"      // like a heading, but its group starts closed
)

// Field is one setting shown in the window, or a heading.
type Field struct {
	Key     string            `json:"key"`
	Type    Kind              `json:"type"`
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

// Sections is the layout of the settings window's Players, Look, Titles & art, Privacy and Advanced tabs (General and
// Help are written in ui.html). Adding a field here adds a control (and its validation).
var Sections = []Section{
	// Players: the players on this computer first, then the services followed through a sign-in.
	{ID: "players", Title: "Players", Fields: []Field{
		{Type: KindHeading, Label: "On this computer"}, // the window puts "Set up the player connection" under it
		{Key: "mpris", Type: KindBool, Label: "Find video players through MPRIS", Help: "Finds VLC, Celluloid, Haruna, SMPlayer and other video players with nothing to set up. Music players and browsers are never shown.", OS: []string{"linux"}},
		{Type: KindFold, Label: "Connection details"},
		{Key: "port", Type: KindInt, Label: "MPC-HC web interface port", Help: "MPC-BE and MPC-QT use it too.", Min: ip(1), Max: ip(65535)},
		{Key: "mpvPipe", Type: KindText, Label: "mpv connection name", Help: "The setup button fills this in. Empty: mpv is not looked for."},
		{Key: "vlcPassword", Type: KindSecret, Label: "VLC web interface password", Help: "The setup button fills this in. Empty: VLC is not looked for."},
		{Key: "vlcPort", Type: KindInt, Label: "VLC web interface port", Help: "8080 unless you changed it in VLC.", Min: ip(1), Max: ip(65535)},
		{Key: "iinaPipe", Type: KindText, Label: "IINA connection", Help: "The setup button fills this in; IINA uses it from its next start. Empty: IINA is not looked for.", OS: []string{"darwin"}},
		{Type: KindHeading, Label: "Kodi"}, // the one player that needs typing
		{Key: "kodiAddress", Type: KindText, Label: "Kodi web server address", Help: "In Kodi, first turn on Settings > Services > Control > Allow remote control via HTTP and set a password. 127.0.0.1:8080 is Kodi on this computer."},
		{Key: "kodiUser", Type: KindText, Label: "Kodi user name", Help: "It is kodi unless you changed it."},
		{Key: "kodiPassword", Type: KindSecret, Label: "Kodi password", Help: "Empty: Kodi is not looked for."},
		{Type: KindHeading, Label: "Plex"}, // the window puts the sign-in under it
		{Key: "plexAddress", Type: KindText, Label: "Plex server address (optional)", Help: "Only if this computer can't reach your server by itself, for example http://192.168.1.20:32400."},
		{Type: KindHeading, Label: "Stremio"},         // the window puts the sign-in under it
		{Type: KindHeading, Label: "Jellyfin / Emby"}, // the window puts the sign-in under it
	}},
	{ID: "look", Title: "Look", Fields: []Field{
		{Key: "activityType", Type: KindChoice, Label: "Style", Options: [][2]string{{string(core.ActivityWatching), "Watching (with progress bar)"}, {string(core.ActivityPlaying), "Playing (classic timer)"}}},
		{Key: "titleAsName", Type: KindBool, Label: "Show the title as the activity name", Help: `Shows "Watching <title>" instead of "Watching MPRP".`},
		// Discord names a stream after a Playing status only. Windows can tell when Discord shares the screen, so the
		// status changes by itself there; the other systems cannot, and offer all the time or never ("auto" is never
		// there, so the setting's default needs no second value).
		{Key: "streamTitle", Type: KindChoice, Label: "Show the title on my streams", OS: []string{"windows"},
			Options: [][2]string{{string(core.StreamAuto), "While Discord shares my screen"}, {string(core.StreamAlways), "Always"}, {string(core.StreamOff), "Never"}},
			Help:    `While you share, your status says "Playing <title>", with a timer instead of the progress bar. Viewers see "Streaming <title>".`},
		{Key: "streamTitle", Type: KindChoice, Label: "Show the title on my streams", OS: []string{"darwin", "linux"},
			Options: [][2]string{{string(core.StreamAuto), "Never"}, {string(core.StreamAlways), "Always"}},
			Help:    `With Always, your status says "Playing <title>" all the time, with a timer instead of the progress bar. Viewers see "Streaming <title>".`},
		{Key: "textProgressBar", Type: KindBool, Label: "Text progress bar while paused or streaming", Help: "Discord can't pause its own bar and shows none on a stream. This one is made of text: ▰▰▱▱."},
		{Key: "richInfo", Type: KindBool, Label: "Genres, rating and director", Help: "Adds a line with what the catalogs know."},
		{Key: "linkButton", Type: KindBool, Label: "Link to the title's page (IMDb, AniList, ...)", Help: "Adds up to two buttons and makes the text and the cover clickable. Others can click them; Discord doesn't let you click your own."},
		{Key: "letterboxdLink", Type: KindBool, Label: "Link to Letterboxd when it has the title", Help: "Instead of IMDb or another catalog. Asks letterboxd.com once per title."},
		// the window shows the five custom lines under the choice while it is Custom (ui.js)
		{Key: "textLines", Type: KindChoice, Label: "Text lines", Help: "The two lines under the title.", Options: [][2]string{{string(core.TextLinesStandard), "Standard"}, {string(core.TextLinesShort), "Short"}, {string(core.TextLinesDetailed), "Detailed"}, {string(core.TextLinesCustom), "Custom"}}},
		{Key: "customLines", Type: KindTextLines, Label: "Custom lines"},
		{Key: "episodeInDetails", Type: KindBool, Label: "Also show S01E02 in the title line", Help: "Discord already shows a season and episode badge."},
	}},
	{ID: "titles", Title: "Titles & art", Fields: []Field{
		{Key: "episodeTitles", Type: KindBool, Label: "Look up episode titles"},
		{Key: "catalogTitle", Type: KindBool, Label: "Use the catalog's spelling of titles", Help: "Brings back what file names can't contain, such as a colon."},
		{Key: "animeTitles", Type: KindChoice, Label: "Anime titles", Options: [][2]string{{string(core.AnimeTitlesAuto), "Closest AniList name (auto)"}, {string(core.AnimeTitlesEnglish), "Always English"}, {string(core.AnimeTitlesRomaji), "Always romaji"}, {string(core.AnimeTitlesFile), "Keep the file's spelling"}}},
		{Key: "useFolderName", Type: KindBool, Label: "Use the folder name when the file is just an episode number"},
		{Type: KindHeading, Label: "Fix a match"},
		// the window draws the list of fixes and the Fix this match dialog for it (ui.js)
		{Key: "matchFixes", Type: KindFixes, Label: "Fix a match"},
		// the legacy form of Fix a match: not in the window any more, but still read and saved as before (a hand-made
		// config.json, the recorded store tests); the program reads them once into matchFixes (MigrateMatchFixes)
		{Key: "artworkAliases", Type: KindMap, Label: "Search under another name", Help: "One per line:  filename title = catalog title", Legacy: true},
		{Key: "artworkOverrides", Type: KindMap, Label: "Pin a cover image", Help: "One per line:  title = https://example.com/poster.jpg", Legacy: true},
		{Type: KindHeading, Label: "More"},
		{Key: "tmdbApiKey", Type: KindSecret, Label: "TMDB API key (optional)", Help: "Free at themoviedb.org/settings/api. Improves matches for some titles."},
		{Key: "folderEpisodeNumbers", Type: KindBool, Label: "Number episodes by their place in the season folder", Help: "For files named with a running production code."},
	}},
	{ID: "privacy", Title: "Privacy", Fields: []Field{
		{Type: KindHeading, Label: "What other people see on Discord"},
		{Key: "hideTitle", Type: KindBool, Label: "Hide what I'm watching", Help: "Shows only \"Watching a video\" or \"Listening to music\", with the progress bar. Nothing is looked up online."},
		{Key: "showSongs", Type: KindBool, Label: "Show songs", Help: "Off: only videos are shown. Songs and audiobooks give no status."},
		{Key: "hideFiles", Type: KindLines, Label: "Never show these files", Help: "One per line: part of a file or folder name, such as Private. * stands for any text and ? for one character, as in *.xyz. Dots and underscores count as spaces. A song's title, artist and album are checked too. On Plex, Jellyfin and Emby the path on the server is checked, and on Plex the library's name, so Kids hides a whole library; on Stremio, the title. A hidden file gives no status and is not looked up."},
		{Key: "pauseClearMinutes", Type: KindInt, Label: "Clear my status when paused for (minutes)", Help: "0 keeps it until you resume. It comes back when you play again or seek.", Min: ip(0), Max: ip(1440)},
		{Type: KindHeading, Label: "What online services see"},
		{Key: "showArtwork", Type: KindBool, Label: "Look up cover art and titles online", Help: "Off: no title is sent to a catalog."},
		{Key: "disabledSources", Type: KindSources, Label: "Services that may see your titles", Help: "Your titles go to these services to find covers and details. A service that is off is never contacted.", Sources: core.Sources},
	}},
	{ID: "advanced", Title: "Advanced", Fields: []Field{
		{Type: KindHeading, Label: "Discord"},
		{Key: "clientId", Type: KindText, Label: "Discord application ID", Help: "To show a name and pictures of your own, make an application at discord.com/developers/applications."},
		{Key: "pollInterval", Type: KindInt, Label: "Check every (ms)", Min: ip(1000), Max: ip(60000)},
		{Type: KindHeading, Label: "Maintenance"}, // the window puts the settings folder and Restore defaults under it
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

// ByKey finds a setting by its key (headings and folds are labels, not settings, and are never found).
func ByKey(key string) (Field, bool) {
	for _, f := range AllFields() {
		if f.Key == key && f.Key != "" {
			return f, true
		}
	}
	return Field{}, false
}
