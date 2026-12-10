package core

import "strings"

// ---- songs: music played in a video player ------------------------------------------------------------------

// Song is what a song's own tags say; a part is "" when they do not say it.
type Song struct{ Title, Artist, Album string }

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

// MusicMedia is a song's title when its tags give none: its file name without folder and ending, as it is. The
// file-name rules for videos are not used ("01 Sample Song" is a track number, not an episode).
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

// SongActivity is the status of a song and the text the window and the log show for it ("Artist - Title"). With the
// title as the name the title is the name, the artist the first line and the album the second (while it plays; a
// pause shows its usual line); without it one line holds "Artist - Title". The album is left out when it is the
// title (a single), and a missing artist or album lets the other move up. Without a title tag the file name is the
// title. A song is shown as it is: no stream form and no custom text lines, as these are for videos.
func SongActivity(info *Info, cfg *Config, now int64, song Song) (*Activity, string) {
	media := MusicMedia(info.File)
	if song.Title != "" {
		media.Title, media.Display = song.Title, song.Title
	}
	display := joinNonEmpty(" - ", song.Artist, media.Display)
	c := *cfg
	c.StreamTitle = StreamOff
	c.TextLines = TextLinesStandard
	a := BuildActivity(info, &c, now, media, nil)
	Listening(a)
	switch {
	case a == nil:
	case a.Name == "": // the title is not the name: no room for more than one line
		a.Details = clip(display)
	default:
		album := song.Album
		if strings.EqualFold(album, media.Display) {
			album = ""
		}
		first, second := song.Artist, album
		if first == "" {
			first, second = album, ""
		}
		a.Details = clipText(first)
		if info.State == StatePlaying {
			a.State = clipText(second)
		}
	}
	return a, display
}
