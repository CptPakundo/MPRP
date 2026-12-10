// Package songtags reads a song's own title, artist and album from the tags inside its file: ID3v2 (MP3), Vorbis
// comments (FLAC, Ogg Vorbis, Opus) and MP4 atoms (M4A). Files come from anywhere, so every size read from a file is
// checked against what is there, every loop has a limit, and a file that is cut off or made to hurt gives an empty
// Song. Pictures are stepped over, never loaded. The tags are only read, never changed, and nothing goes online.
package songtags

import (
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/CptPakundo/MPRP/internal/core"
)

// maxField is the longest tag text taken (a status line holds 128 characters); a longer one is skipped.
const maxField = 4 << 10

// Read gives the tags of the song file at path; the zero Song when it has none or cannot be read.
func Read(path string) core.Song {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() { // opening a pipe would wait for ever
		return core.Song{}
	}
	f, err := os.Open(path)
	if err != nil {
		return core.Song{}
	}
	defer f.Close()
	return parse(io.NewSectionReader(f, 0, st.Size()))
}

// parse knows the format by the file's first bytes, not by its ending (many files carry a wrong one).
func parse(r *io.SectionReader) core.Song {
	var head [8]byte
	if _, err := r.ReadAt(head[:], 0); err != nil {
		return core.Song{}
	}
	switch {
	case string(head[:3]) == "ID3":
		return id3(r)
	case string(head[:4]) == "fLaC":
		return flac(r)
	case string(head[:4]) == "OggS":
		return ogg(r)
	case string(head[4:]) == "ftyp":
		return mp4(r)
	}
	return core.Song{}
}

// tidy is text for a status line: control characters out, spaces trimmed. Text that is not UTF-8 is not text.
func tidy(s string) string {
	if !utf8.ValidString(s) {
		return ""
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// names joins several values (artists) the way the status shows them.
func names(parts []string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}
