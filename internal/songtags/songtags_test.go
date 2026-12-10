package songtags

import (
	"bytes"
	"encoding/binary"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/CptPakundo/MPRP/internal/core"
)

var want = core.Song{Title: "Sample Song", Artist: "Sample Artist", Album: "Sample Album"}

// ---- files built in memory, one per format ----------------------------------------------------------------------

func be32(n int) []byte { return binary.BigEndian.AppendUint32(nil, uint32(n)) }
func le32(n int) []byte { return binary.LittleEndian.AppendUint32(nil, uint32(n)) }
func cat(parts ...[]byte) []byte {
	return bytes.Join(parts, nil)
}
func picture(n int) []byte { return bytes.Repeat([]byte{0xAB}, n) }

func synchsafe32(n int) []byte {
	return []byte{byte(n >> 21 & 0x7F), byte(n >> 14 & 0x7F), byte(n >> 7 & 0x7F), byte(n & 0x7F)}
}

// id3Frame is a frame of ID3v2.3 or 2.4 (version 3 or 4).
func id3Frame(ver int, id string, body []byte) []byte {
	size := be32(len(body))
	if ver == 4 {
		size = synchsafe32(len(body))
	}
	return cat([]byte(id), size, []byte{0, 0}, body)
}

func id3Tag(ver int, frames ...[]byte) []byte {
	body := cat(frames...)
	return cat([]byte{'I', 'D', '3', byte(ver), 0, 0}, synchsafe32(len(body)), body, make([]byte, 20), []byte("audio"))
}

func utf16Text(s string) []byte {
	b := []byte{1, 0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

// unsynchronised is a 2.3 tag as old taggers wrote it with the tag-wide flag: a zero after each 0xFF that a zero or
// 0xE0 to 0xFF follows (a frame's size is still the one from before), and the tag's size is the longer one.
func unsynchronised(frames ...[]byte) []byte {
	var body []byte
	for _, c := range cat(frames...) {
		if n := len(body); n > 0 && body[n-1] == 0xFF && (c == 0 || c >= 0xE0) {
			body = append(body, 0)
		}
		body = append(body, c)
	}
	return cat([]byte{'I', 'D', '3', 3, 0, 0x80}, synchsafe32(len(body)), body)
}

func mp3() []byte {
	return id3Tag(3,
		id3Frame(3, "APIC", picture(2000)), // a picture before the text
		id3Frame(3, "TIT2", utf16Text("Sample Song")),
		id3Frame(3, "TPE1", append([]byte{0}, "Sample Artist"...)),
		id3Frame(3, "TALB", append([]byte{3}, "Sample Album"...)),
		id3Frame(3, "APIC", picture(2000)))
}

// vorbisBlock is a comment block: vendor, then each comment with its length.
func vorbisBlock(comments ...string) []byte {
	b := cat(le32(5), []byte("vendr"), le32(len(comments)))
	for _, c := range comments {
		b = cat(b, le32(len(c)), []byte(c))
	}
	return b
}

var songComments = []string{"TITLE=Sample Song", "artist=Sample Artist", "ALBUM=Sample Album"}

func flacFile() []byte {
	block := func(typ byte, last bool, body []byte) []byte {
		if last {
			typ |= 0x80
		}
		return cat([]byte{typ}, be32(len(body))[1:], body)
	}
	return cat([]byte("fLaC"), block(0, false, make([]byte, 34)), block(6, false, picture(2000)),
		block(4, false, vorbisBlock(songComments...)), block(6, true, picture(2000)))
}

// oggFile lays packets out in pages of at most 255 segments, a packet running on into the next page when it must.
func oggFile(packets ...[]byte) []byte {
	var out, segs, data []byte
	flush := func() {
		out = cat(out, []byte("OggS"), []byte{0, 0}, make([]byte, 20), []byte{byte(len(segs))}, segs, data)
		segs, data = nil, nil
	}
	for _, p := range packets {
		for {
			if len(segs) == 255 {
				flush()
			}
			n := min(len(p), 255)
			segs, data, p = append(segs, byte(n)), append(data, p[:n]...), p[n:]
			if n < 255 {
				break
			}
		}
	}
	flush()
	return out
}

func vorbisFile() []byte {
	mbp := "METADATA_BLOCK_PICTURE=" + string(picture(2000))
	comments := append([]string{mbp}, songComments...) // the picture first
	return oggFile([]byte("\x01vorbis----"), cat([]byte("\x03vorbis"), vorbisBlock(comments...), []byte{1}), []byte("\x05vorbis"))
}

func opusFile() []byte {
	return oggFile([]byte("OpusHead----"), cat([]byte("OpusTags"), vorbisBlock(songComments...)))
}

func mp4Atom(name string, body ...[]byte) []byte {
	b := cat(body...)
	return cat(be32(8+len(b)), []byte(name), b)
}

func mp4Item(name, text string) []byte {
	return mp4Atom(name, mp4Atom("data", be32(1), be32(0), []byte(text)))
}

func m4aFile() []byte {
	ilst := mp4Atom("ilst", mp4Atom("covr", picture(2000)), mp4Item("\xa9nam", "Sample Song"), mp4Item("\xa9ART", "Sample Artist"),
		mp4Item("\xa9alb", "Sample Album"), mp4Atom("covr", picture(2000)))
	return cat(mp4Atom("ftyp", []byte("M4A \x00\x00\x00\x00")), mp4Atom("mdat", picture(3000)),
		mp4Atom("moov", mp4Atom("trak"), mp4Atom("udta", mp4Atom("meta", be32(0), ilst))))
}

func parseBytes(b []byte) core.Song {
	return parse(io.NewSectionReader(bytes.NewReader(b), 0, int64(len(b))))
}

// ---- what is read ----------------------------------------------------------------------------------------------

func TestEveryFormat(t *testing.T) {
	for name, file := range map[string][]byte{"MP3 (ID3v2.3)": mp3(), "FLAC": flacFile(), "Ogg Vorbis": vorbisFile(), "Opus": opusFile(), "M4A": m4aFile()} {
		if got := parseBytes(file); got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
}

func TestID3Forms(t *testing.T) {
	text := func(enc byte, s string) []byte { return append([]byte{enc}, s...) }
	for name, c := range map[string]struct {
		file []byte
		want core.Song
	}{
		"ID3v2.2": {cat([]byte("ID3\x02\x00\x00"), synchsafe32(40), []byte("TT2\x00\x00\x06"), text(0, "Title"), []byte("TP1\x00\x00\x06"), text(0, "Artis"), make([]byte, 20)),
			core.Song{Title: "Title", Artist: "Artis"}},
		"ID3v2.4, two artists": {id3Tag(4, id3Frame(4, "TPE1", append([]byte{3}, "Artist One\x00Artist Two"...)), id3Frame(4, "TIT2", text(3, "Sample Song"))),
			core.Song{Title: "Sample Song", Artist: "Artist One, Artist Two"}},
		"UTF-16 without a mark": {id3Tag(3, id3Frame(3, "TIT2", []byte{2, 0, 'H', 0, 'i'})), core.Song{Title: "Hi"}},
		"Latin-1 accents":       {id3Tag(3, id3Frame(3, "TIT2", []byte{0, 'C', 'a', 'f', 0xE9})), core.Song{Title: "Café"}},
		"Windows-1252 under a Latin-1 label": {id3Tag(3, id3Frame(3, "TIT2", []byte{0, 'D', 'o', 'n', 0x92, 't'}), id3Frame(3, "TPE1", []byte{0, 'C', 0x9C, 'u', 'r'})),
			core.Song{Title: "Don’t", Artist: "Cœur"}},
		"Shift-JIS under a Latin-1 label": {id3Tag(3, id3Frame(3, "TIT2", []byte{0, 0x83, 0x65, 0x83, 0x58, 0x83, 0x67})), core.Song{}},
		"UTF-8 under a Latin-1 label":     {id3Tag(3, id3Frame(3, "TIT2", text(0, "Café"))), core.Song{Title: "Café"}},
		"another alphabet's code page": {id3Tag(3, id3Frame(3, "TIT2", []byte{0, 0xCF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2}), id3Frame(3, "TPE1", text(0, "Sample Artist"))),
			core.Song{Artist: "Sample Artist"}},
		"control characters and spaces": {id3Tag(3, id3Frame(3, "TIT2", text(3, "  Sample\r\n Song\x00\x00"))), core.Song{Title: "Sample Song"}},
		"a compressed frame is passed over": {id3Tag(3, cat([]byte("TIT2"), be32(2), []byte{0, 0x80}, text(0, "x")), id3Frame(3, "TPE1", text(0, "Sample Artist"))),
			core.Song{Artist: "Sample Artist"}},
		"a frame running past the tag into the audio": {cat([]byte("ID3\x03\x00\x00"), synchsafe32(20), []byte("TIT2"), be32(15), []byte{0, 0, 3}, []byte("Sample Son"), []byte("g audio audio")), core.Song{}},
		"unsynchronised as a whole, in UTF-16": {unsynchronised(id3Frame(3, "TIT2", utf16Text("Sample Song")), id3Frame(3, "TPE1", utf16Text("Sample Artist")),
			id3Frame(3, "TALB", utf16Text("Sample Album"))), want},
		"ID3v2.4, only the tag says unsynchronised": {cat([]byte("ID3\x04\x00\x80"), synchsafe32(20), []byte("TIT2"), synchsafe32(8), []byte{0, 0},
			[]byte{1, 0xFF, 0x00, 0xFE, 'H', 0, 'i', 0}, make([]byte, 2)), core.Song{Title: "Hi"}},
		"a 3 MB cover in front of the texts": {id3Tag(3, id3Frame(3, "APIC", picture(3<<20)), id3Frame(3, "TIT2", text(3, "Sample Song"))), core.Song{Title: "Sample Song"}},
		"no tag":                             {[]byte("plain bytes, no tag at all"), core.Song{}},
	} {
		if got := parseBytes(c.file); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestVorbisSeveralArtistsAndAPictureSpanningPages(t *testing.T) {
	big := "METADATA_BLOCK_PICTURE=" + string(picture(200_000)) // longer than any text taken, over three pages
	file := oggFile([]byte("\x01vorbis"), cat([]byte("\x03vorbis"), vorbisBlock(big, "TITLE=Sample Song", "ARTIST=Artist One", "ARTIST=Artist Two")))
	if got, w := parseBytes(file), (core.Song{Title: "Sample Song", Artist: "Artist One, Artist Two"}); got != w {
		t.Errorf("%+v, want %+v", got, w)
	}
}

func TestReadFromAFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "song.mp3")
	if err := os.WriteFile(path, mp3(), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Read(path); got != want {
		t.Errorf("%+v", got)
	}
	for _, p := range []string{dir, filepath.Join(dir, "missing.mp3")} { // a folder, a file that is not there
		if got := Read(p); got != (core.Song{}) {
			t.Errorf("Read(%q) = %+v", p, got)
		}
	}
}

// ---- files made to hurt ------------------------------------------------------------------------------------------

// Sizes that lie: a field says it holds far more than the file does.
func TestSizesThatLie(t *testing.T) {
	huge := []byte{0xFF, 0xFF, 0xFF, 0xFF}
	for name, file := range map[string][]byte{
		"ID3 frame":       cat([]byte("ID3\x03\x00\x00"), synchsafe32(100), []byte("TIT2"), huge, []byte{0, 0}, make([]byte, 90)),
		"ID3 tag":         cat([]byte("ID3\x04\x00\x40"), huge, huge, make([]byte, 50)),
		"FLAC block":      cat([]byte("fLaC\x04\xFF\xFF\xFF"), le32(0), huge),
		"Vorbis comment":  cat([]byte("fLaC\x84\x00\x00\x20"), le32(0), huge, huge, make([]byte, 20)),
		"Vorbis vendor":   cat([]byte("fLaC\x84\x00\x00\x20"), huge, make([]byte, 28)),
		"MP4 atom":        cat(be32(1<<31), []byte("ftyp"), make([]byte, 20)),
		"MP4 64-bit atom": cat(be32(1), []byte("moov"), binary.BigEndian.AppendUint64(nil, 1<<63), make([]byte, 20)),
		"MP4 nested":      mp4Atom("ftyp", mp4Atom("moov", cat(be32(1<<30), []byte("udta")))),
	} {
		start := time.Now()
		if got := parseBytes(file); got != (core.Song{}) {
			t.Errorf("%s: %+v", name, got)
		}
		if time.Since(start) > time.Second {
			t.Errorf("%s: took %v", name, time.Since(start))
		}
	}
}

var samples = map[string][]byte{"MP3": mp3(), "FLAC": flacFile(), "Ogg Vorbis": vorbisFile(), "Opus": opusFile(), "M4A": m4aFile()}

// A file cut off at every length, and with bytes changed, is read without a panic and soon; whatever comes back is a
// song of tidy text.
func TestCutAndBrokenFiles(t *testing.T) {
	start := time.Now()
	rng := rand.New(rand.NewSource(1))
	for name, file := range samples {
		for n := range file {
			parseBytes(file[:n])
		}
		for i := 0; i < 3000; i++ {
			broken := bytes.Clone(file)
			for j := 0; j < 1+i%4; j++ {
				broken[rng.Intn(len(broken))] = byte(rng.Intn(256))
			}
			if s := parseBytes(broken); len(s.Title) > maxField || len(s.Album) > maxField {
				t.Fatalf("%s: a text beyond the cap", name)
			}
		}
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("took %v", d)
	}
}

func FuzzParse(f *testing.F) {
	for _, file := range samples {
		f.Add(file)
	}
	f.Fuzz(func(t *testing.T, file []byte) { parseBytes(file) })
}

// countingReader counts the reads made of a file.
type countingReader struct {
	r     io.ReaderAt
	reads int
}

func (c *countingReader) ReadAt(p []byte, off int64) (int, error) {
	c.reads++
	return c.r.ReadAt(p, off)
}

// A thousand title items with a thousand children each (8 MB) must not be searched child by child: one look at each
// item's first child is enough to see it holds no text.
func TestACraftedM4ADoesNotKeepTheReaderBusy(t *testing.T) {
	children := bytes.Repeat(mp4Atom("free"), 1000)
	var items [][]byte
	for i := 0; i < 1000; i++ {
		items = append(items, mp4Atom("\xa9nam", children))
	}
	file := cat(mp4Atom("ftyp", []byte("M4A \x00\x00\x00\x00")), mp4Atom("moov", mp4Atom("udta", mp4Atom("meta", be32(0), mp4Atom("ilst", cat(items...))))))
	c := &countingReader{r: bytes.NewReader(file)}
	if got := parse(io.NewSectionReader(c, 0, int64(len(file)))); got != (core.Song{}) {
		t.Errorf("%+v", got)
	}
	if c.reads > 5000 {
		t.Errorf("%d reads", c.reads)
	}
}

// Latin-1 text: Western text is read (Windows-1252 for 0x80 to 0x9F); another code page under that label is not.
func TestLatin1CodePages(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"Été":                 {"\xc9t\xe9", "Été"},
		"Ça":                  {"\xc7a", "Ça"},
		"Où":                  {"O\xf9", "Où"},
		"Ö":                   {"\xd6", "Ö"},
		"Größe":               {"Gr\xf6\xdfe", "Größe"},
		"créée":               {"cr\xe9\xe9e", "créée"},
		"Don't with 0x92":     {"Don\x92t", "Don\u2019t"},
		"Cyrillic and ASCII":  {"Song \xcf\xf0\xe8\xec\xe5\xf0 (remix)", ""},
		"Cyrillic short":      {"\xf2\xfb", ""},
		"GBK":                 {"Jay Chou Song \xb5\xc4\xcf\xe3", ""},
		"Shift-JIS katakana":  {"\x83\x65\x83\x58\x83\x67", ""},
		"Shift-JIS lead 0x92": {"\x92n\x8b\xe5", ""},
	} {
		if got := latin1([]byte(c.in)); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// What a tagger writes for "nothing" is nothing; the same words from Kodi are another matter (kodi's own test).
func TestNothingWrittenIsEmpty(t *testing.T) {
	tag := func(title, artist, album string) []byte {
		return id3Tag(3, id3Frame(3, "TIT2", append([]byte{3}, title...)), id3Frame(3, "TPE1", append([]byte{3}, artist...)), id3Frame(3, "TALB", append([]byte{3}, album...)))
	}
	if got := parseBytes(tag("Track 01", "UNKNOWN artist", "unknown Album")); got != (core.Song{}) {
		t.Errorf("%+v", got)
	}
	if got := parseBytes(tag("Track 1", "Sample Artist", "Sample Album")); got != (core.Song{Artist: "Sample Artist", Album: "Sample Album"}) {
		t.Errorf("%+v", got)
	}
	if got := parseBytes(tag("Track Record", "Sample Artist", "")); got.Title != "Track Record" {
		t.Errorf("a real title that starts with Track: %+v", got)
	}
}
