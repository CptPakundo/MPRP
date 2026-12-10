package core

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ---- songs: music played in a video player ------------------------------------------------------------------

// Song is what a song's own tags say; a part is "" when they do not say it.
type Song struct{ Title, Artist, Album string }

// maxSongText is the most bytes of one tag text kept; a status line shows 128 characters of it anyway.
const maxSongText = 256

// NewSong is the one way to make a Song, from what a file or a player says: line breaks, other control characters and
// runs of spaces become one space, a text that is not UTF-8 is dropped, every text is capped, and the artists are
// joined with ", ".
func NewSong(title string, artists []string, album string) Song {
	var names []string
	size := 0
	for _, a := range artists {
		if size > maxSongText {
			break
		}
		if a = songText(a); a != "" {
			names, size = append(names, a), size+len(a)
		}
	}
	return Song{Title: songText(title), Artist: songText(strings.Join(names, ", ")), Album: songText(album)}
}

// reAddrInText is a web address anywhere in a text ("Live (https://...)").
var reAddrInText = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://\S+`)

func songText(s string) string {
	if !utf8.ValidString(s) {
		return ""
	}
	s = strings.Map(func(r rune) rune {
		if r == 0xFEFF || unicode.Is(unicode.Bidi_Control, r) {
			return -1 // the byte order mark and direction marks are no text: they only turn a title around or hide in it
		}
		return r
	}, s)
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == utf8.RuneError
	}), " ")
	s = reAddrInText.ReplaceAllStringFunc(s, StreamAddress) // no sign-in or key of an address goes out
	if len(s) > maxSongText {
		cut := maxSongText
		for !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	return strings.TrimSpace(s)
}

// IsSong reports whether what plays is a song: the player said so (Kodi, which also plays radio and discs that have no
// music ending), or the file ends like a music file. A song in a video player is shown as "Listening to" and is not
// looked up in the movie and TV catalogs.
func (i *Info) IsSong() bool { return i.Song != nil || isAudioFile(i.File) }

// audioExt lists the endings of music files, which video players open too.
var audioExt = map[string]bool{
	".mp3": true, ".flac": true, ".ogg": true, ".oga": true, ".opus": true, ".wav": true, ".m4a": true, ".aac": true,
	".wma": true, ".ape": true, ".alac": true, ".aiff": true, ".aif": true, ".mka": true, ".wv": true, ".dsf": true,
	".dff": true, ".mid": true, ".midi": true, ".mpc": true, ".tta": true, ".m4b": true, ".mp2": true,
}

// isAudioFile reports whether a file name (or path or URL) ends like a music file.
func isAudioFile(file string) bool {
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
// title, shown alone (no artist in front of it). A song is shown as it is: no stream form and no custom text lines, as
// these are for videos.
func SongActivity(info *Info, cfg *Config, now int64) (*Activity, string) {
	var song Song
	if info.Song != nil {
		song = *info.Song
	}
	media := MusicMedia(info.File)
	display := media.Display // the file name, when the tags have no title: no artist in front of that
	if song.Title != "" {
		media.Title, media.Display = song.Title, song.Title
		display = joinNonEmpty(" - ", song.Artist, song.Title)
	}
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
