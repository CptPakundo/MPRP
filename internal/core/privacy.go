package core

import "strings"

// ---- privacy mode: files that are never shown, and hiding the title ----------------------------------------

// MatchesHideList reports whether a playing file is on the user's "don't show" list. Each entry is matched without
// regard to case against the whole path (folders and file name, with / and \ treated alike) and means "the path
// contains this text". An entry with * or ? is a wildcard instead: it has to match the whole file name or the whole
// path, where * stands for any run of characters and ? for any one character.
func MatchesHideList(file, fullDir string, entries []string) bool {
	if file == "" || len(entries) == 0 {
		return false
	}
	name := normHidePath(file)
	full := name
	if dir := normHidePath(fullDir); dir != "" {
		full = strings.TrimRight(dir, "/") + "/" + name
	}
	for _, e := range entries {
		p := normHidePath(strings.TrimSpace(e))
		if p == "" {
			continue
		}
		if strings.ContainsAny(p, "*?") {
			if wildMatch(p, name) || wildMatch(p, full) {
				return true
			}
			continue
		}
		if strings.Contains(full, p) {
			return true
		}
	}
	return false
}

// audioExt lists the endings of music files, which video players open too.
var audioExt = map[string]bool{
	".mp3": true, ".flac": true, ".ogg": true, ".oga": true, ".opus": true, ".wav": true, ".m4a": true, ".aac": true,
	".wma": true, ".ape": true, ".alac": true, ".aiff": true, ".aif": true, ".mka": true, ".wv": true, ".dsf": true,
	".dff": true, ".mid": true, ".midi": true, ".mpc": true, ".tta": true,
}

// IsAudioFile reports whether a file name (or path or URL) ends like a music file: a song in a video player is shown
// as "Listening to", and is not looked up in the movie and TV catalogs.
func IsAudioFile(file string) bool {
	file = StreamAddress(file)
	dot := strings.LastIndexByte(file, '.')
	if dot < 0 || strings.ContainsAny(file[dot:], `/\`) {
		return false
	}
	return audioExt[strings.ToLower(file[dot:])]
}

// StreamAddress drops the query and the fragment of a web address (text holding "://"), where a signed address keeps
// its token. A local path or file name stays as it is: "#" and "?" are legal in file names.
func StreamAddress(file string) string {
	if i := strings.IndexAny(file, "?#"); i >= 0 && strings.Contains(file, "://") {
		return file[:i]
	}
	return file
}

// StreamTail is the name of a stream: the last part of its address, without the query. It is empty when the address
// ends at its server: the server's own name says nothing about the title.
func StreamTail(addr string) string {
	rest := strings.TrimRight(StreamAddress(addr), "/")
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+len("://"):]
	}
	i := strings.LastIndexByte(rest, '/')
	if i < 0 {
		return ""
	}
	return rest[i+1:]
}

// StreamName cuts the query or fragment off a name that a reader took from a stream's address, so that a signed
// address does not put its token on Discord or into the catalog searches. A name that is nothing but a query stays
// as it is, because an empty name would hide the stream altogether.
func StreamName(name string) string {
	if i := strings.IndexAny(name, "?#"); i > 0 {
		return name[:i]
	}
	return name
}

// MusicMedia is a song's title: its file name without folder and ending, as it is. The file-name rules for videos are
// not used ("01 Sample Song" is a track number, not an episode).
func MusicMedia(file string) *Media {
	name := StreamAddress(file)
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		name = name[:dot]
	}
	name = strings.TrimSpace(strings.ReplaceAll(name, "_", " "))
	if name == "" {
		name = "Music"
	}
	m := newMedia()
	m.Title, m.Display = name, name
	return m
}

// Listening turns a Watching activity into a Listening one (for music).
func Listening(a *Activity) {
	if a != nil && a.Type == activityWatching {
		a.Type = activityListening
	}
}

func normHidePath(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, `\`, "/"))
}

// wildMatch matches pattern against s where * is any run of characters (including none) and ? any single character.
func wildMatch(pattern, s string) bool {
	p, t := []rune(pattern), []rune(s)
	pi, ti, star, mark := 0, 0, -1, 0
	for ti < len(t) {
		switch {
		case pi < len(p) && (p[pi] == '?' || p[pi] == t[ti]):
			pi++
			ti++
		case pi < len(p) && p[pi] == '*':
			star, mark = pi, ti
			pi++
		case star >= 0:
			pi = star + 1
			mark++
			ti = mark
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

// HiddenActivity is the status shown when the title is hidden: no name, folder, cover, details or buttons, only that
// something is being watched, and where it is (the progress bar, or the pause text).
func HiddenActivity(info *Info, cfg *Config, now int64) *Activity {
	if info == nil {
		return nil
	}
	c := *cfg
	c.TitleAsName, c.RichInfo, c.LinkButton, c.EpisodeInDetails, c.CatalogTitle, c.ShowArtwork = false, false, false, false, false, false
	c.StreamTitle = StreamOff       // a hidden title names nothing, on a stream either
	c.TextLines = TextLinesStandard // and no text lines of the user's reach it
	plain := &Info{File: "video", State: info.State, Position: info.Position, Duration: info.Duration, Rate: info.Rate}
	a := BuildActivity(plain, &c, now, nil, nil)
	if a == nil {
		return nil
	}
	a.Details = "Watching a video"
	a.Buttons = nil
	a.Assets = nil
	if cfg.LargeImageKey != "" {
		a.Assets = &Assets{LargeImage: cfg.LargeImageKey, LargeText: clipText(cfg.AppName)}
	}
	return a
}
