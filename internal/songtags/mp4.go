package songtags

import (
	"encoding/binary"
	"io"

	"github.com/CptPakundo/MPRP/internal/core"
)

// maxAtoms is how many atoms of one level are looked at while searching it.
const maxAtoms = 1000

// atom is one box of an MP4 file: its four-letter name and where its content lies.
type atom struct {
	name       string
	start, end int64
}

// mp4 reads iTunes-style tags: moov > udta > meta > ilst holds one atom per tag (©nam title, ©ART artist, ©alb album),
// each with a "data" atom inside. Every atom starts with its size and name; the size is checked against its
// parent, so a wrong one ends the search. The audio (mdat) and the picture (covr) are stepped over by their sizes.
func mp4(r *io.SectionReader) core.Song {
	var title, artist, album string
	from, to := int64(0), r.Size()
	for _, name := range []string{"moov", "udta", "meta", "ilst"} {
		a, ok := findAtom(r, from, to, name)
		if !ok {
			return core.Song{}
		}
		from, to = a.start, a.end
		if name == "meta" {
			from += 4 // version and flags come first
		}
	}
	for pos, n := from, 0; n < maxAtoms; n++ {
		a, ok := readAtom(r, pos, to)
		if !ok {
			break
		}
		pos = a.end
		var dst *string
		switch a.name {
		case "\xa9nam":
			dst = &title
		case "\xa9ART":
			dst = &artist
		case "\xa9alb":
			dst = &album
		}
		if dst != nil && *dst == "" {
			*dst = mp4Text(r, a)
		}
	}
	return core.NewSong(title, []string{artist}, album)
}

// mp4Text is the text in an item's "data" atom (its first child): four bytes of type (1 is UTF-8) and four of language, then the text.
func mp4Text(r *io.SectionReader, item atom) string {
	d, ok := readAtom(r, item.start, item.end) // the first child: a crafted file has thousands of others to search
	if !ok || d.name != "data" || d.end-d.start < 8 || d.end-d.start > maxField+8 {
		return ""
	}
	b := make([]byte, d.end-d.start)
	if _, err := r.ReadAt(b, d.start); err != nil || b[3] != 1 {
		return ""
	}
	return string(b[8:])
}

// findAtom is the first atom called name between from and to.
func findAtom(r *io.SectionReader, from, to int64, name string) (atom, bool) {
	for n := 0; n < maxAtoms; n++ {
		a, ok := readAtom(r, from, to)
		if !ok {
			break
		}
		if a.name == name {
			return a, true
		}
		from = a.end
	}
	return atom{}, false
}

// readAtom reads the atom at pos, which must lie inside [pos, limit). Size 1 means a 64-bit size follows, 0 means to the end.
func readAtom(r *io.SectionReader, pos, limit int64) (atom, bool) {
	var h [16]byte
	room := limit - pos
	if room < 8 {
		return atom{}, false
	}
	if _, err := r.ReadAt(h[:min(room, 16)], pos); err != nil {
		return atom{}, false
	}
	size, head := uint64(binary.BigEndian.Uint32(h[:4])), int64(8)
	switch size {
	case 0:
		size = uint64(room)
	case 1:
		if room < 16 {
			return atom{}, false
		}
		size, head = binary.BigEndian.Uint64(h[8:]), 16
	}
	if size < uint64(head) || size > uint64(room) {
		return atom{}, false
	}
	return atom{name: string(h[4:8]), start: pos + head, end: pos + int64(size)}, true
}
