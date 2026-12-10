package songtags

import (
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/CptPakundo/MPRP/internal/core"
)

// The limits of an ID3 tag: how many frames are looked at (the text frames come long before), and how much of a tag is
// held in memory when it must be unsynchronised as a whole.
const (
	maxFrames    = 256
	maxUnsyncTag = 256 << 10
)

// frameKinds are the text frames wanted, by name in 2.3 and 2.4 and in 2.2: t title, a artists, b album.
var frameKinds = map[string]byte{"TIT2": 't', "TT2": 't', "TPE1": 'a', "TP1": 'a', "TALB": 'b', "TAL": 'b'}

// id3 reads the ID3v2.2, 2.3 and 2.4 tag at the start of the file: a header, then frames, each with its own size. A
// frame that is not wanted (a picture, lyrics) is stepped over by its size without being read.
func id3(r *io.SectionReader) core.Song {
	var title, album string
	var artists []string
	var h [10]byte
	if _, err := r.ReadAt(h[:], 0); err != nil || h[3] < 2 || h[3] > 4 {
		return core.Song{}
	}
	ver, unsync := h[3], h[5]&0x80 != 0
	end := min(10+synchsafe(h[6:10]), r.Size())
	idLen, hdrLen := int64(4), int64(10)
	if ver == 2 {
		idLen, hdrLen = 3, 6
	}
	var src io.ReaderAt = r // where the frames are read from
	if unsync && ver < 4 {
		// Before 2.4 the whole tag was unsynchronised (a zero put after an 0xFF that a zero or 0xE0 to 0xFF follows)
		// and a frame's size counts the bytes from before: undo it first, then walk the frames over what is left. A
		// tag beyond the cap ends the walk where it is cut.
		body := make([]byte, min(end-10, maxUnsyncTag))
		if _, err := r.ReadAt(body, 10); err != nil {
			return core.Song{}
		}
		body = bytes.ReplaceAll(body, []byte{0xFF, 0x00}, []byte{0xFF})
		src, end = bytes.NewReader(append(h[:], body...)), 10+int64(len(body))
	}
	pos := int64(10)
	if h[5]&0x40 != 0 && ver >= 3 { // an extended header sits before the frames
		var e [4]byte
		if _, err := src.ReadAt(e[:], pos); err != nil {
			return core.Song{}
		}
		if ver == 4 {
			pos += synchsafe(e[:]) // counts its own four bytes
		} else {
			pos += 4 + int64(binary.BigEndian.Uint32(e[:]))
		}
	}
	for n := 0; n < maxFrames && pos+hdrLen <= end; n++ {
		var f [10]byte
		if _, err := src.ReadAt(f[:hdrLen], pos); err != nil || f[0] == 0 { // 0: the padding after the frames
			break
		}
		var size int64
		var flags uint16
		switch ver {
		case 2:
			size = int64(f[3])<<16 | int64(f[4])<<8 | int64(f[5])
		case 3:
			size, flags = int64(binary.BigEndian.Uint32(f[4:8])), binary.BigEndian.Uint16(f[8:10])
		default:
			size, flags = synchsafe(f[4:8]), binary.BigEndian.Uint16(f[8:10])
		}
		pos += hdrLen
		if size > end-pos {
			break // cut off, or a size that is not one
		}
		if kind := frameKinds[string(f[:idLen])]; kind != 0 && size <= maxField {
			body := make([]byte, size)
			if _, err := src.ReadAt(body, pos); err == nil || err == io.EOF {
				if v := id3Text(frameBody(body, ver, flags, unsync)); len(v) > 0 {
					switch {
					case kind == 't' && title == "":
						title = v[0]
					case kind == 'a' && artists == nil:
						artists = v
					case kind == 'b' && album == "":
						album = v[0]
					}
				}
			}
		}
		pos += size
	}
	return core.NewSong(title, artists, album)
}

// frameBody undoes what a frame's flags say was done to its bytes (tagUnsync: the whole tag's flag). nil: compressed or
// encrypted, so unreadable.
func frameBody(b []byte, ver byte, flags uint16, tagUnsync bool) []byte {
	unsync, lead := false, 0
	switch ver {
	case 3:
		if flags&0x00C0 != 0 { // compressed, encrypted
			return nil
		}
		if flags&0x0020 != 0 { // a group byte
			lead = 1
		}
	case 4:
		if flags&0x000C != 0 {
			return nil
		}
		unsync = tagUnsync || flags&0x0002 != 0 // 2.4 undoes it frame by frame; some taggers set only the tag's flag
		if flags&0x0040 != 0 {
			lead++
		}
		if flags&0x0001 != 0 { // the length the frame had before, four bytes
			lead += 4
		}
	}
	if unsync { // a zero was put after every 0xFF
		b = bytes.ReplaceAll(b, []byte{0xFF, 0x00}, []byte{0xFF})
	}
	if lead > len(b) {
		return nil
	}
	return b[lead:]
}

// synchsafe reads four bytes that hold seven bits each.
func synchsafe(b []byte) int64 {
	return int64(b[0]&0x7F)<<21 | int64(b[1]&0x7F)<<14 | int64(b[2]&0x7F)<<7 | int64(b[3]&0x7F)
}

// id3Text is a text frame: an encoding byte, then one text or several, each ended by a zero (2.4's several artists).
func id3Text(b []byte) []string {
	if len(b) < 2 {
		return nil
	}
	enc, b := b[0], b[1:]
	var parts []string
	for len(b) > 0 {
		end, next := len(b), len(b)
		if enc == 1 || enc == 2 { // UTF-16: the end is two zero bytes on an even place
			for i := 0; i+1 < len(b); i += 2 {
				if b[i] == 0 && b[i+1] == 0 {
					end, next = i, i+2
					break
				}
			}
		} else if i := bytes.IndexByte(b, 0); i >= 0 {
			end, next = i, i+1
		}
		parts = append(parts, id3Decode(enc, b[:end]))
		b = b[next:]
	}
	return parts
}

func id3Decode(enc byte, b []byte) string {
	switch enc {
	case 0:
		return latin1(b)
	case 1, 2:
		order := binary.ByteOrder(binary.LittleEndian)
		switch {
		case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
			order, b = binary.BigEndian, b[2:]
		case len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE:
			b = b[2:]
		case enc == 2:
			order = binary.BigEndian
		}
		u := make([]uint16, len(b)/2)
		for i := range u {
			u[i] = order.Uint16(b[2*i:])
		}
		return string(utf16.Decode(u))
	case 3:
		return string(b)
	}
	return ""
}

// windows1252 is what 0x80 to 0x9F mean in text labelled Latin-1 (there they are control characters nobody writes); the
// five places Windows leaves empty stay control characters, which the song's cleaning drops.
const windows1252 = "€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ"

// latin1 reads text labelled ISO-8859-1. Many old files hold another code page under that label: valid UTF-8 with
// accents is taken as UTF-8, and text whose letters are mostly above 0x7F (or as many as the ASCII ones) is another
// alphabet's code page, which would only be gibberish here: "" (the file name is better). The rest is Windows-1252.
func latin1(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	high, letters := 0, 0
	for _, c := range b {
		switch {
		case c >= 0x80:
			high++
		case c|0x20 >= 'a' && c|0x20 <= 'z':
			letters++
		}
	}
	if high >= letters {
		return ""
	}
	special := []rune(windows1252)
	var s strings.Builder
	for _, c := range b {
		if c >= 0x80 && c < 0xA0 {
			s.WriteRune(special[c-0x80])
		} else {
			s.WriteRune(rune(c))
		}
	}
	return s.String()
}
