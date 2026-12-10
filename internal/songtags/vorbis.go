package songtags

import (
	"encoding/binary"
	"io"
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
)

const (
	maxComments = 1000 // how many comments of a Vorbis comment block are looked at
	maxBlocks   = 128  // how many metadata blocks of a FLAC file are walked to find the comments
	maxPages    = 256  // how many Ogg pages are walked to find the comments (a picture inside them spans many)
)

// flac walks the metadata blocks after "fLaC" (a header of four bytes each, a picture's too) to the comment block.
func flac(r *io.SectionReader) core.Song {
	pos := int64(4)
	for n := 0; n < maxBlocks; n++ {
		var h [4]byte
		if _, err := r.ReadAt(h[:], pos); err != nil {
			break
		}
		size := int64(h[1])<<16 | int64(h[2])<<8 | int64(h[3])
		if h[0]&0x7F == 4 { // VORBIS_COMMENT
			return vorbis(io.NewSectionReader(r, pos+4, size))
		}
		if h[0]&0x80 != 0 { // the last block
			break
		}
		pos += 4 + size
	}
	return core.Song{}
}

// ogg finds the second packet of the stream, which holds the comments of Ogg Vorbis ("\x03vorbis" first) and Opus
// ("OpusTags" first). Its bytes lie in pieces, one in each page it runs through; they are read in place as one stream.
func ogg(r *io.SectionReader) core.Song {
	var parts []io.Reader
	packet, off := 0, int64(0)
	for n := 0; n < maxPages && packet < 2; n++ {
		var h [27]byte
		if _, err := r.ReadAt(h[:], off); err != nil || string(h[:4]) != "OggS" {
			break
		}
		segs := make([]byte, h[26])
		if _, err := r.ReadAt(segs, off+27); err != nil {
			break
		}
		data := off + 27 + int64(len(segs)) // where this page's data starts
		start, length, total := data, int64(0), int64(0)
		for _, s := range segs { // a segment under 255 bytes ends its packet
			switch packet {
			case 0:
				start += int64(s)
			case 1:
				length += int64(s)
			}
			total += int64(s)
			if s < 255 && packet < 2 {
				packet++
			}
		}
		if length > 0 {
			parts = append(parts, io.NewSectionReader(r, start, length))
		}
		off = data + total
	}
	p := io.MultiReader(parts...)
	var magic [8]byte
	if _, err := io.ReadFull(p, magic[:7]); err != nil {
		return core.Song{}
	}
	if string(magic[:7]) != "\x03vorbis" {
		if _, err := io.ReadFull(p, magic[7:]); err != nil || string(magic[:]) != "OpusTags" {
			return core.Song{}
		}
	}
	return vorbis(p)
}

// vorbis reads a comment block (shared by FLAC, Ogg Vorbis and Opus): a vendor text, then a count of comments, each
// "KEY=value" with its length in front, all lengths little-endian. A comment too long to keep (an embedded picture
// is one) is stepped over unread. Several ARTIST comments are several artists.
func vorbis(r io.Reader) core.Song {
	var song core.Song
	var artists []string
	skip := func(n int64) bool { _, err := io.CopyN(io.Discard, r, n); return err == nil }
	length := func() (int64, bool) {
		var b [4]byte
		_, err := io.ReadFull(r, b[:])
		return int64(binary.LittleEndian.Uint32(b[:])), err == nil
	}
	vendor, ok := length()
	if !ok || !skip(vendor) {
		return song
	}
	count, ok := length()
	for i := int64(0); ok && i < min(count, maxComments); i++ {
		var n int64
		if n, ok = length(); !ok {
			break
		}
		if n > maxField {
			ok = skip(n)
			continue
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(r, buf); err != nil {
			break
		}
		key, value, found := strings.Cut(string(buf), "=")
		if !found {
			continue
		}
		switch strings.ToUpper(key) {
		case "TITLE":
			if song.Title == "" {
				song.Title = tidy(value)
			}
		case "ARTIST":
			artists = append(artists, tidy(value))
		case "ALBUM":
			if song.Album == "" {
				song.Album = tidy(value)
			}
		}
	}
	song.Artist = names(artists)
	return song
}
