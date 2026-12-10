// Package songtags reads a song's own title, artist and album from the tags inside its file: ID3v2 (MP3), Vorbis
// comments (FLAC, Ogg Vorbis, Opus) and MP4 atoms (M4A). Files come from anywhere, so every size read from a file is
// checked against what is there, every loop has a limit, and a file that is cut off or made to hurt gives an empty
// Song. A picture in FLAC, Ogg and M4A is stepped over by its size; an ID3 tag is read whole up to 4 MB, so that a
// cover in front of the texts does not hide them. The tags are only read, never changed, and nothing goes online.
package songtags

import (
	"io"
	"os"
	"regexp"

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

// nothingWritten is what CD rippers and taggers write when they know nothing: the file name says more.
var nothingWritten = regexp.MustCompile(`(?i)^(track \d+|unknown artist|unknown album)$`)

// parse reads the tags and drops what only says that there are none.
func parse(r *io.SectionReader) core.Song {
	song := inFormat(r)
	for _, text := range []*string{&song.Title, &song.Artist, &song.Album} {
		if nothingWritten.MatchString(*text) {
			*text = ""
		}
	}
	return song
}

// inFormat knows the format by the file's first bytes, not by its ending (many files carry a wrong one).
func inFormat(r *io.SectionReader) core.Song {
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
