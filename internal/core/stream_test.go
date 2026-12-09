package core

import (
	"encoding/json"
	"strings"
	"testing"
)

// streamSecret stands for a key or password in an address; no name may hold it.
const streamSecret = "SECRET123"

// The name a player reports for a stream, in the forms the players give it: a secret of the address never stays in it,
// a real title does.
func TestStreamTitle(t *testing.T) {
	const s = streamSecret
	for _, c := range []struct{ name, title, addr, want string }{
		// what players make of a signed address
		{"the last part with its query", "Sample.mkv?token=" + s, "https://h/a/Sample.mkv?token=" + s, "Sample.mkv"},
		{"mpv: decoded, then cut at the query's slash", s + "=", "https://h/a/Sample.mkv?sig=ab%2F" + s + "%3D", "Sample.mkv"},
		{"VLC: cut at a slash in the query", s, "https://h/a/Sample.mkv?sig=ab/" + s, "Sample.mkv"},
		{"MPC: cut, then decoded", s + "+c", "https://h/a/Sample.mkv?sig=a/" + s + "%2Bc", "Sample.mkv"},
		{"the same, not decoded", s + "%3D", "https://h/a/Sample.mkv?sig=a/" + s + "%3D", "Sample.mkv"},
		{"a plus as a space", s + " c", "https://h/a/Sample.mkv?sig=a/" + s + "+c", "Sample.mkv"},
		{"the whole address as the title", "https://h/a/Sample.mkv?token=" + s, "https://h/a/Sample.mkv?token=" + s, "Sample.mkv"},
		{"the address with words around it", "Sample.mkv?token=" + s + " - mpv", "https://h/a/Sample.mkv?token=" + s, "Sample.mkv"},
		{"a key alone with words around it", "stream?" + s + " - mpv", "https://h/live/stream?" + s, "stream"},
		{"a name without an ending", "stream?" + s, "https://h/live/stream?" + s, "stream"},
		{"a fragment", "Sample.mkv#" + s, "https://h/a/Sample.mkv#" + s, "Sample.mkv"},
		{"nothing but a query", "?token=" + s, "https://h:8000/?token=" + s, "h:8000"},
		{"an escaped question mark", "Sample.mkv?token=" + s, "https://h/a/Sample.mkv%3Ftoken=" + s, "Sample.mkv"},
		// a sign-in before the server
		{"no path", "me:" + s + "@h:8000", "http://me:" + s + "@h:8000", "h:8000"},
		{"no path, decoded", "me:" + s + "/@h", "http://me:" + s + "%2F@h", "h"},
		{"an escaped slash in the password", s + "@h:8080", "http://me:p%2F" + s + "@h:8080", "h:8080"},
		{"the whole decoded address, # in the password", "http://me:" + s + "#w@h/live/", "http://me:" + s + "%23w@h/live/", "live"},
		{"the address without its sign-in", "http://h/a/Sample.mkv", "http://me:" + s + "@h/a/Sample.mkv", "Sample.mkv"},
		// the address is not known
		{"a query behind an ending", "Sample Show 1.mkv?token=" + s, "", "Sample Show 1.mkv"},
		{"a query behind a name without spaces", "stream#t=" + s, "", "stream"},
		{"only a query, no address", "?token=" + s, "", ""},
		// real titles stay
		{"a title", "Sample Movie (2020)?", "https://h/a/Sample.mkv?token=" + s, "Sample Movie (2020)?"},
		{"a title that the query also holds", "Sample Show", "https://h/play?key=" + s + "&title=Sample+Show", "Sample Show"},
		{"a title with # and =", "Sample Show #1 = 2", "", "Sample Show #1 = 2"},
		{"the address's clean last part", "Sample Show #1.mkv", "https://h/Sample%20Show%20%231.mkv?token=" + s, "Sample Show #1.mkv"},
		{"the last part of an address with nothing to hide", "Sample.mkv", "https://h/a/Sample.mkv", "Sample.mkv"},
		{"a title like an address", "Sample://Show", "https://h/a/Sample.mkv", "Sample://Show"},
		{"a short fragment is no key", "Sample Show #1", "https://h/a/Sample.mkv#1", "Sample Show #1"},
		{"a short fragment on a disc", "Sample Show #1", "dvd:///D:/#1", "Sample Show #1"},
		{"a file name at the end of a query", "Sample.Show.S01E02.mkv", "https://h/download?path=/tv/Sample.Show.S01E02.mkv", "Sample.Show.S01E02.mkv"},
		{"a key before a file name", s + "&f=Sample.mkv", "https://h/a/Show?sig=a/" + s + "&f=Sample.mkv", "Show"},
		// a name that is an address itself
		{"an address as the title, no address known", "https://me:" + s + "@h/a/Sample.mkv", "", "Sample.mkv"},
		{"another address as the title", "HTTPS://h/a/Sample.mkv?" + s, "https://h2/b/Other.mkv", "Sample.mkv"},
		{"behind the player's own prefix", "me:" + s + "@h:8080", "lavf://http://me:" + s + "@h:8080", "h:8080"},
		{"an address with nothing in it", "dvd://", "dvd://", "dvd://"},
		{"no name stays no name", "", "dvd:///D:/", ""},
	} {
		if got := StreamTitle(c.title, c.addr); got != c.want {
			t.Errorf("%s: StreamTitle(%q, %q) = %q, want %q", c.name, c.title, c.addr, got, c.want)
		}
	}
}

func TestStreamAddressAndTail(t *testing.T) {
	for _, c := range []struct{ in, cut, tail string }{
		{"http://h/a/b.mkv?x=1#y", "http://h/a/b.mkv", "b.mkv"},
		{"http://h/a/b.mkv#y?x=1", "http://h/a/b.mkv", "b.mkv"},
		{"http://me:pw@h:80/a/b.mkv", "http://h:80/a/b.mkv", "b.mkv"},
		{"http://h/a/b@c.mkv", "http://h/a/b@c.mkv", "b@c.mkv"},
		{"http://h/a?mail=me@h2", "http://h/a", "a"},
		{"http://h/Sample%20Show%20100%.mkv", "http://h/Sample%20Show%20100%.mkv", "Sample Show 100%.mkv"},
		{"http://h/%ff.mkv", "http://h/%ff.mkv", "%ff.mkv"},
		{"http://h/a/", "http://h/a/", "a"},
		{"http://h/Sample.mkv%3Ftoken=x", "http://h/Sample.mkv%3Ftoken=x", "Sample.mkv"},
		{"http://h:8000", "http://h:8000", "h:8000"},
		{"https://h/?t=1", "https://h/", "h"},
	} {
		if got := StreamAddress(c.in); got != c.cut {
			t.Errorf("StreamAddress(%q) = %q, want %q", c.in, got, c.cut)
		}
		if got := StreamTail(c.in); got != c.tail {
			t.Errorf("StreamTail(%q) = %q, want %q", c.in, got, c.tail)
		}
	}
}

func TestStreamAddressLeavesLocalNamesAlone(t *testing.T) {
	for _, p := range []string{`D:\Videos\Show #1?.mkv`, "/videos/x/Show #1?.mkv", "Show #1?.mkv", "file:///D:/Videos/Show #1.mkv"} {
		if got := StreamAddress(p); got != p {
			t.Errorf("StreamAddress(%q) = %q", p, got)
		}
	}
}

// A stream's secrets must reach neither the name nor the folder names: MPC-HC and MPC-BE report the address as it is,
// where a query may hold a "/". A local path keeps its "#" and "?", which are legal in file names.
func TestParseVariablesCutsAStreamsSecrets(t *testing.T) {
	page := func(file, path, dir string) string {
		return `<p id="file">` + file + `</p><p id="filepath">` + path + `</p><p id="filedir">` + dir +
			`</p><p id="state">2</p><p id="position">1000</p><p id="duration">60000</p><p id="playbackrate">1</p>`
	}
	const secret = streamSecret
	for _, c := range []struct{ name, file, path, dir, wantFile, wantDir string }{
		{"query on the name", "Sample.Show.S01E02.mkv?X-Token=" + secret, "http://media.example/parts/1/Sample.Show.S01E02.mkv?X-Token=" + secret,
			"", "Sample.Show.S01E02.mkv", "http://media.example/parts/1"},
		{"the tail of a query with a slash", "b", "http://media.example/parts/Sample.Show.S01E02.mkv?sig=" + secret + "/b",
			"", "Sample.Show.S01E02.mkv", "http://media.example/parts"},
		{"a query that holds slashes does not make folders", "y", "http://media.example/Sample.mkv?p=/" + secret + "/x/y",
			"http://media.example/Sample.mkv?p=/" + secret + "/x", "Sample.mkv", "http://media.example"},
		{"a fragment", "Sample.mkv#t=" + secret, "https://media.example/v/Sample.mkv#t=" + secret, "", "Sample.mkv", "https://media.example/v"},
		{"a playlist with a query only", "stream.m3u8?token=" + secret, "https://media.example/live/stream.m3u8?token=" + secret,
			"", "stream.m3u8", "https://media.example/live"},
		{"the address in the file only", "https://media.example/v/Sample.mkv?token=" + secret, "", "", "Sample.mkv", ""},
		{"the address in the folder only", "Sample.mkv", "", "https://media.example/v?token=" + secret, "Sample.mkv", "https://media.example/v"},
		{"nothing but a query after the server", "?token=" + secret, "https://media.example/?token=" + secret, "", "media.example", "https://media.example"},
		{"a name from the player is kept", "Sample Show S01E02.mkv", "https://media.example/v/Sample%20Show%20S01E02.mkv?t=" + secret,
			"", "Sample Show S01E02.mkv", "https://media.example/v"},
		{"a password before the server is not a folder", "S01E02.mkv", "http://me:" + secret + "@media.example/S01E02.mkv",
			"http://me:" + secret + "@media.example", "S01E02.mkv", "http://media.example"},
		{"an IPTV server's folders are the sign-in", "12345.mkv", "http://media.example:8080/series/me/" + secret + "/12345.mkv",
			"http://media.example:8080/series/me/" + secret, "12345.mkv", ""},
		{"the same without the first folder", "12345", "http://media.example:8080/me/" + secret + "/12345", "", "12345", ""},
		{"an IPTV server's short number", "87.mkv", "http://media.example/movie/me/" + secret + "/87.mkv", "", "87.mkv", ""},
		{"an IPTV channel's short number", "45.ts", "http://media.example/me/" + secret + "/45.ts", "", "45.ts", ""},
		{"a password that begins like a number", "02.mkv", "http://media.example/series/me/7" + secret + "/02.mkv", "", "02.mkv", ""},
		{"a season folder with a year", "02.mkv", "http://media.example/series/Sample Show/Season 1 (2020)/02.mkv", "",
			"02.mkv", "http://media.example/series/Sample Show/Season 1 (2020)"},
		{"a folder of specials", "02.mkv", "http://media.example/series/Sample Show/Specials/02.mkv", "",
			"02.mkv", "http://media.example/series/Sample Show/Specials"},
		{"an escaped season folder", "02.mkv", "http://media.example/series/Sample%20Show/Season%201/02.mkv", "",
			"02.mkv", "http://media.example/series/Sample%20Show/Season%201"},
		{"folders of a home server stay", "02.mkv", "http://media.example/series/Sample Show/Season 1/02.mkv", "",
			"02.mkv", "http://media.example/series/Sample Show/Season 1"},
		// local paths: nothing is cut
		{"a local name with # and ?", "Show #1?.mkv", `D:\Videos\Sample Show\Show #1?.mkv`, `D:\Videos\Sample Show`, "Show #1?.mkv", `D:\Videos\Sample Show`},
		{"a local folder with #", "02.mkv", `D:\Videos\Show #1\02.mkv`, `D:\Videos\Show #1`, "02.mkv", `D:\Videos\Show #1`},
	} {
		in := ParseVariables(page(c.file, c.path, c.dir))
		if in == nil {
			t.Fatalf("%s: not read", c.name)
		}
		if in.File != c.wantFile || in.FullDir != c.wantDir {
			t.Errorf("%s: file %q dir %q, want %q and %q", c.name, in.File, in.FullDir, c.wantFile, c.wantDir)
		}
		for _, d := range in.Dir {
			if strings.Contains(d, secret) {
				t.Errorf("%s: folder name %q holds the secret", c.name, d)
			}
		}
		// the Never show list still sees the whole address
		if stream := strings.Contains(c.path, "://"); stream != (len(in.Where) == 1 && in.Where[0] == c.path) {
			t.Errorf("%s: Where = %q", c.name, in.Where)
		}
		cfg := DefaultConfig()
		if a := BuildActivity(in, &cfg, 1_700_000_000_000, nil, nil); a != nil {
			if b, _ := json.Marshal(a); strings.Contains(string(b), secret) {
				t.Errorf("%s: the status holds the secret: %s", c.name, b)
			}
		}
	}
}
