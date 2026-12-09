package core

import (
	"strings"

	"github.com/CptPakundo/MPRP/internal/jsre"
)

// ---- MPC-HC variables.html ---------------------------------------------------------

// toEnd is the end position for u16slice when everything from the start position on is wanted.
const toEnd = 1 << 30

// The playback states an Info reports (Info.State). The numbers are MPC-HC's own (variables.html), which the other
// readers map onto.
const (
	StateNone    = -1 // no file open
	StateStopped = 0
	StatePaused  = 1
	StatePlaying = 2
	StateSeeking = 3 // MPC-QT's page while it seeks; the engine reads it as playing
)

// Info is what the player reports about the current file (MPC-HC's web interface, or mpv's IPC).
type Info struct {
	File     string
	Dir      []string // folder names, nearest first
	FullDir  string
	State    int // StateNone, StateStopped, StatePaused or StatePlaying
	Position int // ms
	Duration int // ms
	Rate     float64
	Player   string // which player answered (set by the engine)
	// Where is where a server keeps the item (Plex: its library name and file path; Jellyfin, Emby: the file path, when
	// the server gives it). The Never show list matches each like a file path; they are never shown, logged or sent.
	Where []string
}

var (
	reEntDecRun = re(`(?:&#\d+;)+`, "g")
	reEntHexRun = re(`(?:&#x[0-9a-f]+;)+`, "gi")
	reSepAny    = re(`[\\/]`, "")
	reLastSeg   = re(`[\\/][^\\/]*$`, "")
	reSepRun    = re(`[\\/]+`, "")
	reDriveTop  = re(`^[A-Za-z]:$`, "")
	reVarP      = re(`<p\s+id="([A-Za-z]+)"\s*>([\s\S]*?)<\/p>`, "g")
)

// decodeNumeric replaces runs of numeric entities. A run is decoded as a unit so that UTF-16 surrogate halves
// written as separate entities (&#55357;&#56832;) join into one character, like they do in a JavaScript string.
// bad is set when an entity is beyond U+10FFFF (JavaScript's String.fromCodePoint throws there).
func decodeNumeric(s string, runRe *jsre.Regexp, base int, bad *bool) string {
	return runRe.Replace(s, func(m *jsre.Match) string {
		var units []int
		for _, e := range strings.Split(m.Str(0), ";") {
			if e == "" {
				continue
			}
			digits := e[2:]
			if base == 16 {
				digits = digits[1:]
			}
			n := 0
			for _, c := range digits {
				if base == 16 {
					n = n*16 + hexv(c)
				} else {
					n = n*10 + int(c-'0')
				}
				if n > 0x10FFFF {
					*bad = true
					return ""
				}
			}
			units = append(units, n)
		}
		var b strings.Builder
		for i := 0; i < len(units); i++ {
			u := units[i]
			if u >= 0xD800 && u < 0xDC00 && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] < 0xE000 {
				b.WriteRune(0x10000 + (rune(u)-0xD800)<<10 + (rune(units[i+1]) - 0xDC00))
				i++
				continue
			}
			b.WriteRune(rune(u)) // a lone surrogate becomes U+FFFD
		}
		return b.String()
	})
}

func decodeEntities(s string) (string, bool) {
	bad := false
	s = decodeNumeric(s, reEntDecRun, 10, &bad)
	s = decodeNumeric(s, reEntHexRun, 16, &bad)
	for _, p := range [][2]string{{"&quot;", `"`}, {"&apos;", "'"}, {"&lt;", "<"}, {"&gt;", ">"}, {"&amp;", "&"}} {
		s = strings.ReplaceAll(s, p[0], p[1])
	}
	return s, !bad
}

func hexv(c rune) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	}
	return int(c-'A') + 10
}

func fullDirOf(filepath, filedir string) string {
	if filepath != "" && reSepAny.Test(filepath) {
		return reLastSeg.ReplaceStr(filepath, "")
	}
	return filedir
}

// maxDirs is how many folder names above the file dirOf keeps (the nearest ones).
const maxDirs = 4

// dirOf lists the folder names of the playing file, nearest first (["Season 1", "Show Name", "TV"]).
func dirOf(filepath, filedir string) []string {
	var out []string
	for _, x := range reSepRun.Split(fullDirOf(filepath, filedir)) {
		if x != "" && !reDriveTop.Test(x) {
			out = append(out, x)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if len(out) > maxDirs {
		out = out[:maxDirs]
	}
	return out
}

// ParseVariables reads MPC-HC's /variables.html. It returns nil when the page is not an MPC variables page.
func ParseVariables(html string) *Info {
	raw := map[string]string{}
	for _, m := range reVarP.FindAll(html) {
		v, ok := decodeEntities(trim(m.Str(2)))
		if !ok {
			return nil // an impossible character makes the page unreadable
		}
		raw[Lower(m.Str(1))] = v
	}
	if _, ok := raw["state"]; !ok {
		return nil
	}
	rate := parseFloat(raw["playbackrate"])
	if !(rate > 0) {
		rate = 1
	}
	st, okState := parseIntJS(raw["state"])
	if !okState {
		st = NA
	}
	pos, _ := parseIntJS(raw["position"])
	dur, _ := parseIntJS(raw["duration"])
	file, path, dir := streamVars(raw["file"], raw["filepath"], raw["filedir"])
	return NewInfo(file, path, dir, st, pos, dur, rate)
}

// streamVars takes a stream's signed query out of the variables a player reported: the address (the path, or the file
// when only it holds one) and the folder lose it, and the name is the last part of the cut address. A local path is
// not touched.
func streamVars(file, path, dir string) (string, string, string) {
	dir = StreamAddress(dir)
	switch {
	case strings.Contains(path, "://"):
		return streamFile(file, path), StreamAddress(path), dir
	case strings.Contains(file, "://"):
		return StreamTail(file), path, dir
	}
	return file, path, dir
}

// streamFile keeps the name a player gave for a stream unless it is, or lies in, the address's query; then the name
// is the last part of the address.
func streamFile(file, addr string) string {
	i := strings.IndexAny(addr, "?#")
	if file != "" && !strings.ContainsAny(file, "?#") && (i < 0 || !strings.Contains(addr[i:], file)) {
		return file
	}
	return StreamTail(addr)
}

// NewInfo builds an Info from a file name, its full path and folder (either may be empty), the playback state
// (-1 none, 0 stopped, 1 paused, 2 playing), position and duration in milliseconds and the playback speed.
func NewInfo(file, filePath, fileDir string, state, position, duration int, rate float64) *Info {
	return &Info{
		File:     file,
		Dir:      dirOf(filePath, fileDir),
		FullDir:  fullDirOf(filePath, fileDir),
		State:    state,
		Position: position,
		Duration: duration,
		Rate:     rate,
	}
}

// PlayerOf names the player that served a /variables.html page. MPC-BE says so in the page title; MPC-QT imitates
// MPC-HC's page (title and body class included) but spells one variable "playbackRate", where MPC-HC and MPC-BE write
// "playbackrate". Only markup is looked at, never the file name or path the page also carries.
func PlayerOf(html string) string {
	switch {
	case strings.Contains(html, "<title>MPC-BE"):
		return MPCBE.Name()
	case strings.Contains(html, `<p id="playbackRate">`):
		return MPCQT.Name()
	}
	return MPCHC.Name()
}
