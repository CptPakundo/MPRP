package kodi

import (
	"context"
	"encoding/json"
	"slices"

	"net/http"
	"net/http/httptest"

	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/core"
)

// fakeKodi answers Kodi's JSON-RPC methods with answers shaped like Kodi's (JSON-RPC API v12/v13).
func fakeKodi(t *testing.T, players, item string, speed int) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "kodi" || p != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/jsonrpc" || r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			w.WriteHeader(400)
			return
		}
		var result string
		switch req.Method {
		case "Player.GetActivePlayers":
			result = players
		case "Player.GetItem":
			result = `{"item":` + onlyAsked(item, req.Params["properties"]) + `}` // Kodi gives the properties asked for
		case "Player.GetProperties":
			b, _ := json.Marshal(map[string]any{"speed": speed,
				"time":      map[string]int{"hours": 0, "minutes": 1, "seconds": 2, "milliseconds": 500},
				"totaltime": map[string]int{"hours": 0, "minutes": 24, "seconds": 0, "milliseconds": 0}})
			result = string(b)
		default:
			w.Write([]byte(`{"id":1,"jsonrpc":"2.0","error":{"code":-32601,"message":"Method not found."}}`))
			return
		}
		w.Write([]byte(`{"id":1,"jsonrpc":"2.0","result":` + result + `}`))
	}))
	t.Cleanup(s.Close)
	return s
}

// onlyAsked drops from an item what Kodi would not have given: a property that was not asked for (type and label always come).
func onlyAsked(item string, asked any) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(item), &fields) != nil {
		return item
	}
	list, _ := asked.([]any)
	for key := range fields {
		if key != "type" && key != "label" && key != "id" && !slices.Contains(list, any(key)) {
			delete(fields, key)
		}
	}
	b, _ := json.Marshal(fields)
	return string(b)
}

const videoPlayer = `[{"playerid":1,"playertype":"internal","type":"video"}]`

func TestQuery(t *testing.T) {
	for _, c := range []struct {
		name, players, item string
		speed               int
		file, dir           string
		state               int
		where               string
	}{
		{"a library episode", videoPlayer,
			`{"id":7,"type":"episode","label":"Episode title","title":"Episode title","showtitle":"Sample Show","season":1,"episode":2,"year":2020,"file":"smb://nas/shows/Sample Show/S01E02.mkv"}`,
			1, "Sample Show - S01E02 - Episode title", "", 2, "smb://nas/shows/Sample Show/S01E02.mkv"},
		{"a library movie, paused", videoPlayer,
			`{"id":3,"type":"movie","label":"Sample Movie","title":"Sample Movie","showtitle":"","season":-1,"episode":-1,"year":2020,"file":"/storage/movies/Sample.Movie.2020.mkv"}`,
			0, "Sample Movie (2020)", "", 1, "/storage/movies/Sample.Movie.2020.mkv"},
		{"a file outside the library", videoPlayer,
			`{"type":"unknown","label":"Sample.Show.S01E02.mkv","title":"","showtitle":"","season":-1,"episode":-1,"year":0,"file":"D:\\Videos\\Sample Show\\Sample.Show.S01E02.mkv"}`,
			1, "Sample.Show.S01E02.mkv", `D:\Videos\Sample Show`, 2, `D:\Videos\Sample Show\Sample.Show.S01E02.mkv`},
		{"a stream with a signed query and request headers", videoPlayer,
			`{"type":"unknown","label":"x","title":"","showtitle":"","season":-1,"episode":-1,"year":0,"file":"https://media.example/a/Sample.Show.S01E02.mkv?token=SECRET#f"}`,
			1, "Sample.Show.S01E02.mkv", "", 2, "https://media.example/a/Sample.Show.S01E02.mkv?token=SECRET#f"},
		{"a share's file with a # in its name", videoPlayer,
			`{"type":"unknown","label":"x","title":"","showtitle":"","season":-1,"episode":-1,"year":0,"file":"smb://nas/shows/Sample Show #1.mkv"}`,
			1, "Sample Show #1.mkv", "", 2, "smb://nas/shows/Sample Show #1.mkv"},
		{"a web address with headers", videoPlayer,
			`{"type":"unknown","label":"x","title":"","showtitle":"","season":-1,"episode":-1,"year":0,"file":"https://media.example/a/Sample.Show.S01E03.mkv|Authorization=SECRET"}`,
			1, "Sample.Show.S01E03.mkv", "", 2, "https://media.example/a/Sample.Show.S01E03.mkv|Authorization=SECRET"},
		{"an address that ends in a folder: the title", videoPlayer,
			`{"type":"unknown","label":"x","title":"Sample Show 3","showtitle":"","season":-1,"episode":-1,"year":0,"file":"https://media.example/play/?id=1"}`,
			1, "Sample Show 3", "", 2, "https://media.example/play/?id=1"},
		{"a title that is the query", videoPlayer,
			`{"type":"unknown","label":"x","title":"?token=SECRET","showtitle":"","season":-1,"episode":-1,"year":0,"file":"https://media.example/play/?token=SECRET"}`,
			1, "play", "", 2, "https://media.example/play/?token=SECRET"},
		{"the same without a title: a clean label", videoPlayer,
			`{"type":"unknown","label":"Sample Label","title":"","showtitle":"","season":-1,"episode":-1,"year":0,"file":"https://media.example/play/?id=1"}`,
			1, "Sample Label", "", 2, "https://media.example/play/?id=1"},
		{"a label that is the query", videoPlayer,
			`{"type":"unknown","label":"?token=SECRET","title":"","showtitle":"","season":-1,"episode":-1,"year":0,"file":"https://media.example/?token=SECRET"}`,
			1, "media.example", "", 2, "https://media.example/?token=SECRET"},
		{"a password before the server", videoPlayer,
			`{"type":"unknown","label":"me:SECRET@media.example","title":"","showtitle":"","season":-1,"episode":-1,"year":0,"file":"rtsp://me:SECRET@media.example"}`,
			1, "media.example", "", 2, "rtsp://me:SECRET@media.example"},
		{"a song", `[{"playerid":0,"playertype":"internal","type":"audio"}]`,
			`{"type":"song","label":"Sample Song","title":"Sample Song","file":"/music/01 Sample Artist - Sample Song.flac"}`,
			1, "01 Sample Artist - Sample Song.flac", "/music", 2, "/music/01 Sample Artist - Sample Song.flac"},
		{"nothing playing", `[]`, `{}`, 1, "", "", 0, ""},
	} {
		s := fakeKodi(t, c.players, c.item, c.speed)
		in, err := (&Reader{}).Query(context.Background(), s.URL, "kodi", "secret")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		where := ""
		if len(in.Where) > 0 {
			where = in.Where[0]
		}
		if in.File != c.file || in.FullDir != c.dir || in.State != c.state || where != c.where {
			t.Errorf("%s: %+v", c.name, in)
		}
		if c.state > 0 && (in.Position != 62500 || in.Duration != 1440000) {
			t.Errorf("%s: position %d of %d", c.name, in.Position, in.Duration)
		}
	}
}

// A song's artists and album come from Kodi itself (its file may be on another device); a field of another shape
// costs the song that field, not the answer.
func TestSongWords(t *testing.T) {
	const audio = `[{"playerid":0,"playertype":"internal","type":"audio"}]`
	for _, c := range []struct {
		name, item string
		want       *core.Song // nil: no song
	}{
		{"artists and album", `{"type":"song","label":"x","title":"Sample Song","artist":["Artist One","Artist Two"],"album":"Sample Album","file":"smb://nas/music/a.flac"}`,
			&core.Song{Title: "Sample Song", Artist: "Artist One, Artist Two", Album: "Sample Album"}},
		{"Kodi leaves them out", `{"type":"song","label":"x","title":"Sample Song","file":"smb://nas/music/a.flac"}`, &core.Song{Title: "Sample Song"}},
		{"nothing at all", `{"type":"song","label":"x","title":"","file":"smb://nas/music/a.flac"}`, &core.Song{}},
		{"fields of the wrong shape", `{"type":"song","label":"x","title":"Sample Song","artist":{"a":1},"album":7,"file":"smb://nas/music/a.flac"}`, &core.Song{Title: "Sample Song"}},
		{"what a disc says is all there is", `{"type":"song","label":"x","title":"Track 1","artist":["Unknown Artist"],"file":"smb://nas/music/a.flac"}`, &core.Song{Title: "Track 1", Artist: "Unknown Artist"}},
		{"line breaks and spaces", `{"type":"song","label":"x","title":" Sample\nSong ","artist":["Artist\r\nOne"],"album":"Sample\tAlbum","file":"smb://nas/music/a.flac"}`,
			&core.Song{Title: "Sample Song", Artist: "Artist One", Album: "Sample Album"}},
		{"a slash stays", `{"type":"song","label":"x","title":"AC/DC","artist":["AC/DC"],"file":"smb://nas/music/a.flac"}`, &core.Song{Title: "AC/DC", Artist: "AC/DC"}},
		{"a stream's address as the title", `{"type":"song","label":"x","title":"https://me:SECRET@radio.example/live/song.mp3?token=SECRET","file":"https://me:SECRET@radio.example/live/song.mp3?token=SECRET"}`, &core.Song{Title: "song.mp3"}},
		{"only the sign-in and the server as the title", `{"type":"song","label":"x","title":"me:SECRET@radio.example","file":"https://me:SECRET@radio.example/live/song.mp3"}`, &core.Song{Title: "song.mp3"}},
		{"the same cut off by the player", `{"type":"song","label":"x","title":"song.mp3?token=SECRET","file":"https://radio.example/live/song.mp3?token=SECRET"}`, &core.Song{Title: "song.mp3"}},
		{"live radio", `{"type":"channel","label":"x","title":"Sample Radio","file":"pvr://channels/radio/All channels/pvr.sample_1.pvr"}`, &core.Song{Title: "Sample Radio"}},
		{"a stream Kodi knows nothing about", `{"type":"unknown","label":"Sample Radio","title":"","file":"http://radio.example/live"}`, &core.Song{}},
		{"a file Kodi knows nothing about: its tags are read", `{"type":"unknown","label":"x","title":"","file":"/m/a.flac"}`, nil},
		{"a video has none", `{"type":"movie","label":"x","title":"Sample Movie","artist":["Artist One"],"year":2020,"file":"/m/a.mkv"}`, nil},
	} {
		player := audio
		if strings.Contains(c.item, `"movie"`) {
			player = videoPlayer
		}
		in, err := (&Reader{}).Query(context.Background(), fakeKodi(t, player, c.item, 1).URL, "kodi", "secret")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if (in.Song == nil) != (c.want == nil) || (c.want != nil && *in.Song != *c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, in.Song, c.want)
		}
	}
}

// A path from a Kodi on another device means nothing on this computer: no folder to open or list, but the folder
// names stay for the title and the file's path stays for the Never show list.
func TestAnotherDevicesPathIsNotAFolderHere(t *testing.T) {
	s := fakeKodi(t, videoPlayer, `{"type":"unknown","label":"x","title":"","file":"\\\\host.example\\share\\Sample Show\\Sample.Show.S01E02.mkv"}`, 1)
	toFake := roundTripper(func(r *http.Request) (*http.Response, error) {
		r.URL.Scheme, r.URL.Host = "http", s.Listener.Addr().String()
		return http.DefaultTransport.RoundTrip(r)
	})
	for address, wantDir := range map[string]string{"http://kodi.example:8080": "", "10.0.0.5:8080": "", "127.0.0.1:8080": `\\host.example\share\Sample Show`, "localhost:8080": `\\host.example\share\Sample Show`, "[::1]:8080": `\\host.example\share\Sample Show`} {
		in, err := (&Reader{Client: &http.Client{Transport: toFake}}).Query(context.Background(), address, "kodi", "secret")
		if err != nil {
			t.Fatalf("%s: %v", address, err)
		}
		if in.FullDir != wantDir || len(in.Dir) == 0 || len(in.Where) != 1 {
			t.Errorf("%s: folder %q, names %v, where %v", address, in.FullDir, in.Dir, in.Where)
		}
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
