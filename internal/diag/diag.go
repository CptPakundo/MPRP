// Package diag builds the "Copy diagnostics" text: version, system, the settings that differ from the defaults,
// the current state and the recent log, for pasting into a bug report. Titles and file names stay in: a wrong title can
// only be traced back to the name it came from. Left out are folder paths (they can hold a user name), the paths and
// queries of web addresses, addresses on the home network, sign-ins, keys and the Never show list.
package diag

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/store"
)

// Input is everything the report is made from.
type Input struct {
	Version string
	System  string   // e.g. "Windows 11 (10.0.26300)"
	Players []string // running players by name, e.g. "MPC-BE"
	Config  core.Config
	App     store.App
	Status  engine.Status
	Log     []string
}

// ipv6Colons is the number of colons in an IPv6 address written in full (eight groups).
const ipv6Colons = 7

var (
	// A web address keeps only its server: a user:password@ part, the path and the query go.
	reURL = regexp.MustCompile(`(https?://)(?:[^/\s"'@]*@)?([^/\s"']+)[^\s"']*`)
	// A file name with a query behind it ("Sample.mkv?token=..."): a stream's name, whose query is a key. The query needs
	// a name=value pair right after the "?", so a question mark in a title or a sentence stays.
	reFileQuery = regexp.MustCompile(`(\.[A-Za-z0-9]{2,5})(?:[?#]|%3[Ff]|%23)[A-Za-z0-9_.~%-]+=[^\s"']*`)
	reServer    = regexp.MustCompile(`(server) "[^"]*"`) // a server's name is often a person's or a computer's name
	// A path may contain spaces and apostrophes (a user name like O'Example), so it runs to the ": " that ends it in an
	// error message, to a double quote, or to the end of the line. A path in single quotes is handled first
	// (reQuotedPath): its closing quote is one that is followed by a space, punctuation or the end of the line.
	reQuotedPath = regexp.MustCompile(`'((?:[A-Za-z]:[\\/]|\\\\|//[^/\s']+/|~/|/[^/\s']+/)[^\n]*?)'([\s,.;:)\]]|$)`)
	reWinPath    = regexp.MustCompile(`(^|[^A-Za-z0-9])(?:[A-Za-z]:[\\/]|\\\\)[^"]*?(:\s|"|$)`)
	// A network path written with forward slashes. After a colon it is a web address (already shortened), not a path.
	reUNC = regexp.MustCompile(`(^|[^A-Za-z0-9:/])//[^/\s"]+/[^"]*?(:\s|"|$)`)
	// A Unix path: "~/..." or an absolute path of two or more parts (a lone "/x" could be a title's slash), starting
	// at the line, a space, a bracket or a quote.
	reUnix = regexp.MustCompile(`(^|[\s("'])(?:~|/[^/\s"']+)/[^"]*?(:\s|"|$)`)
	// Go network errors name the host that could not be found.
	reLookup = regexp.MustCompile(`\blookup\s+([^\s:,"]+)(:| on )`)
	// An IPv6 address in brackets, with an optional zone; whether it is one is decided in Redact.
	reBracket6 = regexp.MustCompile(`\[[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]*(?:%[^\]\s]+)?\](?::\d+)?`)
	reFile     = regexp.MustCompile(`file://[^\s"']*`)
	// An IPv4 address is a computer on the user's network; only the loopback address says nothing about them.
	reAddr = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?\b`)
)

// Redact shortens a log line for a bug report: web addresses keep only their server (a path or query can carry a key),
// and folder paths, server names and addresses on the home network are replaced (they can hold a user name or point at
// a user's computer). Titles and file names stay: they are what a report about a wrong title needs.
func Redact(line string) string {
	line = reURL.ReplaceAllString(line, "${1}${2}/…")
	line = reFileQuery.ReplaceAllString(line, "${1}?…")
	line = reFile.ReplaceAllString(line, "file://<path>")
	line = reServer.ReplaceAllString(line, `$1 "…"`)
	line = reQuotedPath.ReplaceAllString(line, "'<path>'$2")
	line = reWinPath.ReplaceAllString(line, "$1<path>$2")
	line = reUNC.ReplaceAllString(line, "$1<path>$2")
	line = reUnix.ReplaceAllString(line, "$1<path>$2")
	line = reLookup.ReplaceAllStringFunc(line, func(m string) string {
		sub := reLookup.FindStringSubmatch(m)
		if strings.EqualFold(sub[1], "localhost") {
			return m
		}
		return "lookup <host>" + sub[2]
	})
	line = reBracket6.ReplaceAllStringFunc(line, func(a string) string {
		inner := a[1:strings.Index(a, "]")]
		// "[12:34:56]" in a log line is a time; an address has "::" or all eight groups.
		if !strings.Contains(inner, "::") && strings.Count(inner, ":") < ipv6Colons {
			return a
		}
		if strings.HasPrefix(a, "[::1]") {
			return a
		}
		return "<address>"
	})
	return reAddr.ReplaceAllStringFunc(line, func(a string) string {
		if strings.HasPrefix(a, "127.") {
			return a
		}
		return "<address>"
	})
}

// changed lists the settings that differ from the defaults. Values that could identify you or what you watch are
// summarised instead of shown.
func changed(cfg core.Config) []string {
	cur, def := asMap(cfg), asMap(core.DefaultConfig())
	var keys []string
	for k := range cur {
		if !reflect.DeepEqual(cur[k], def[k]) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		out = append(out, k+" = "+summarise(k, cur[k]))
	}
	return out
}

func asMap(v any) map[string]any {
	b, _ := json.Marshal(v)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return m
}

// privateKeys are the settings whose value is never shown, only that it is set: keys, sign-ins, accounts and servers.
// TestPrivateKeysCoverEverySignIn fails when a setting whose name says it is one of those is missing here.
var privateKeys = map[string]bool{
	"tmdbApiKey": true, "vlcPassword": true, "kodiUser": true, "kodiPassword": true, "kodiAddress": true, "stremioKey": true,
	"plexToken": true, "plexAccount": true, "plexUser": true, "plexServer": true, "plexServerName": true, "plexClient": true, "plexAddress": true, "plexKey": true,
	"jellyfinAddress": true, "jellyfinToken": true, "jellyfinUser": true, "jellyfinUserName": true, "jellyfinServerName": true, "jellyfinDevice": true,
}

func summarise(key string, v any) string {
	if privateKeys[key] {
		return "(set)"
	}
	switch key {
	case "clientId":
		return "(custom)"
	case "mpvPipe", "iinaPipe":
		return pathSafe(v)
	}
	if strings.HasSuffix(key, "Base") || key == "anilistUrl" {
		return baseSafe(v)
	}
	switch key {
	case "hideFiles":
		return fmt.Sprintf("(%d entries)", count(v)) // the user's private list stays private
	case "artworkOverrides", "matchFixes":
		b, _ := json.Marshal(v)
		return reURL.ReplaceAllString(string(b), "${1}${2}/…") // which titles have a pinned cover, and from which server
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// pathSafe shows a bare name (an mpv pipe name) as it is and anything with a path in it as "(custom path)": a path
// can hold a user's home folder.
func pathSafe(v any) string {
	s, _ := v.(string)
	if strings.ContainsAny(s, `/\~`) {
		return `"(custom path)"`
	}
	b, _ := json.Marshal(s)
	return string(b)
}

// baseSafe shows only the server of a custom web address; anything else with a path in it is "(custom path)".
func baseSafe(v any) string {
	s, _ := v.(string)
	for _, p := range []string{"http://", "https://"} {
		if strings.HasPrefix(strings.ToLower(s), p) {
			rest := s[len(p):]
			if i := strings.IndexAny(rest, "/?#"); i >= 0 {
				return `"` + s[:len(p)+i] + `/…"`
			}
			return `"` + s + `"`
		}
	}
	return pathSafe(s)
}

func count(v any) int {
	switch x := v.(type) {
	case []any:
		return len(x)
	case map[string]any:
		return len(x)
	}
	return 0
}

func yn(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// Report builds the text.
// lineWriter writes one formatted line of the report.
type lineWriter func(f string, a ...any)

func Report(in Input) string {
	var b strings.Builder
	w := lineWriter(func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) })
	writeHeader(w, in)
	writeConnections(w, in)
	writeState(w, in.Status)
	writeAppSettings(w, in.App)
	writeChangedSettings(w, in.Config)
	writeLog(w, in.Log)
	return b.String()
}

func writeHeader(w lineWriter, in Input) {
	w("MPRP diagnostics")
	w("Version: %s", in.Version)
	w("System: %s", in.System)
	if len(in.Players) > 0 {
		w("Players running: %s", strings.Join(in.Players, ", "))
	} else {
		w("Players running: none found")
	}
}

// writeConnections writes the web interface, player connection and sign-in lines and the player hint.
func writeConnections(w lineWriter, in Input) {
	vlc := "off (no password)"
	if in.Config.VlcPassword != "" {
		vlc = fmt.Sprintf("port %d", in.Config.VlcPort)
	}
	w("Web interface port: %d, mpv connection: %s, VLC web interface: %s", in.Config.Port, orNone(strings.Trim(pathSafe(in.Config.MpvPipe), `"`)), vlc)
	plex := "off (not signed in)"
	if in.Config.PlexToken != "" {
		plex = "signed in"
		if in.Config.PlexServer == "" {
			plex += ", no server chosen"
		}
		if in.Config.PlexAddress != "" {
			plex += ", fixed server address"
		}
	}
	w("Plex: %s", plex)
	stremio := "off (not signed in)"
	if in.Config.StremioKey != "" {
		stremio = "signed in"
	}
	w("Stremio: %s", stremio)
	jellyfin := "off (not signed in)"
	if in.Config.JellyfinToken != "" {
		jellyfin = "signed in"
		if in.Config.JellyfinProduct != "" {
			jellyfin += " to a " + in.Config.JellyfinProduct + " server"
		}
	}
	w("Jellyfin / Emby: %s", jellyfin)
	if in.Status.Hint != "" {
		w("Player hint: %s", Redact(in.Status.Hint))
	}
}

func writeState(w lineWriter, st engine.Status) {
	w("")
	w("State")
	w("  Showing on Discord: %s", yn(st.Running))
	w("  Discord: %s", st.Discord)
	if st.PlayerAnswers && st.Player != "" {
		w("  Player reachable: yes (%s)", st.Player)
	} else {
		w("  Player reachable: %s", yn(st.PlayerAnswers))
	}
	w("  Something playing: %s (paused: %s, hidden: %s, cleared while paused: %s)", yn(st.NowPlaying != nil), yn(st.Paused), yn(st.Hidden), yn(st.PauseCleared))
	if st.NowPlaying != nil {
		w("  Now playing: %s", Redact(*st.NowPlaying))
	}
	if st.LastError != nil && *st.LastError != "" {
		w("  Last error: %s", Redact(*st.LastError))
	}
	if len(st.Why) > 0 {
		w("")
		w("Why this title")
		for _, l := range st.Why {
			w("  %s", Redact(l))
		}
	}
}

func writeAppSettings(w lineWriter, app store.App) {
	w("")
	w("App settings")
	w("  start with Windows: %s, show on Discord when the app opens: %s, show window at launch: %s, minimize to the tray: %s, check for updates: %s, install them automatically: %s", yn(app.AutoStart), yn(app.StartPresence), yn(app.OpenWindow), yn(app.MinimizeToTray), yn(app.CheckUpdates), yn(app.AutoUpdate))
	if app.UpdateRepo != store.DefaultUpdateRepo {
		w("  update source: (custom)")
	}
}

func writeChangedSettings(w lineWriter, cfg core.Config) {
	w("")
	w("Settings that differ from the defaults")
	if c := changed(cfg); len(c) == 0 {
		w("  (none)")
	} else {
		for _, l := range c {
			w("  %s", l)
		}
	}
}

func writeLog(w lineWriter, log []string) {
	w("")
	w("Recent log (titles and file names kept; folder paths and web address details left out)")
	if len(log) == 0 {
		w("  (empty)")
	}
	for _, l := range log {
		w("  %s", Redact(l))
	}
}

func orNone(s string) string {
	if s == "" {
		return "(off)"
	}
	return s
}
