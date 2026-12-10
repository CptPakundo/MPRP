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

// maxTag is how much of an ID3 tag is read: the texts stand in front of the pictures, or behind one that is not huge.
const maxTag = 4 << 20

// frameKinds are the text frames wanted, by name in 2.3 and 2.4 and in 2.2: t title, a artists, b album.
var frameKinds = map[string]byte{"TIT2": 't', "TT2": 't', "TPE1": 'a', "TP1": 'a', "TALB": 'b', "TAL": 'b'}

// id3 reads the ID3v2.2, 2.3 and 2.4 tag at the start of the file: a header of ten bytes, then frames, each with its
// name and size in front. What hardly any tagger writes (an extended header, a compressed frame) is not read.
func id3(r *io.SectionReader) core.Song {
	var h [10]byte
	if _, err := r.ReadAt(h[:], 0); err != nil || h[3] < 2 || h[3] > 4 {
		return core.Song{}
	}
	ver, unsync := h[3], h[5]&0x80 != 0
	tag, _ := io.ReadAll(io.NewSectionReader(r, 10, min(synchsafe(h[6:10]), maxTag)))
	if unsync && ver < 4 { // the whole tag, sizes from before; 2.4 does it frame by frame
		tag = undoUnsync(tag)
	}
	idLen, hdrLen := 4, 10
	if ver == 2 {
		idLen, hdrLen = 3, 6
	}
	found := map[byte][]string{}
	for len(tag) > hdrLen && tag[0] != 0 { // 0: the padding after the frames
		kind, size, flags := frameKinds[string(tag[:idLen])], int64(0), byte(0)
		switch ver {
		case 2:
			size = int64(tag[3])<<16 | int64(tag[4])<<8 | int64(tag[5])
		case 3:
			size, flags = int64(binary.BigEndian.Uint32(tag[4:8])), tag[9]
		case 4:
			size, flags = synchsafe(tag[4:8]), tag[9]
		}
		tag = tag[hdrLen:]
		if size > int64(len(tag)) {
			break // cut off, or a size that is not one
		}
		body := tag[:size]
		tag = tag[size:]
		if kind == 0 || size > maxField || found[kind] != nil {
			continue
		}
		if ver == 4 {
			if unsync || flags&0x02 != 0 {
				body = undoUnsync(body)
			}
			if flags&0x01 != 0 && len(body) > 4 { // the length the frame had before, four bytes
				body = body[4:]
			}
			flags &^= 0x03
		}
		if flags == 0 { // else compressed, encrypted or grouped
			found[kind] = id3Text(body)
		}
	}
	return core.NewSong(first(found['t']), found['a'], first(found['b']))
}

// first is the first of some texts, "" when there are none.
func first(texts []string) string {
	if len(texts) == 0 {
		return ""
	}
	return texts[0]
}

// undoUnsync takes out the zero that "unsynchronisation" puts after an 0xFF.
func undoUnsync(b []byte) []byte { return bytes.ReplaceAll(b, []byte{0xFF, 0x00}, []byte{0xFF}) }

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

// westernHigh are the bytes 0x80 to 0x9F that Western text in Windows-1252 uses; the others are the control characters
// of Latin-1 proper, or the lead bytes of another code page.
const westernHigh = "\x80\x85\x8a\x8c\x8e\x91\x92\x93\x94\x95\x96\x97\x99\x9a\x9c\x9e\x9f"

// latin1 reads text labelled ISO-8859-1. Many old files hold another code page under that label: valid UTF-8 with
// accents is taken as UTF-8. Anything else is Windows-1252 only when it looks like Western text: not three accented
// letters in a row, not two more of them than ASCII letters, and no byte that Western text does not use. Otherwise it
// is Cyrillic, Chinese or Japanese read the wrong way, which would only be gibberish here: "" (the file name is better).
func latin1(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	high, letters, run := 0, 0, 0
	for _, c := range b {
		switch {
		case c >= 0x80:
			high++
			run++
			if run >= 3 || (c < 0xA0 && strings.IndexByte(westernHigh, c) < 0) {
				return ""
			}
			continue
		case c|0x20 >= 'a' && c|0x20 <= 'z':
			letters++
		}
		run = 0
	}
	if high-letters >= 2 {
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
