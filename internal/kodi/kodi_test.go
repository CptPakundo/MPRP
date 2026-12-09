package kodi

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
			result = `{"item":` + item + `}`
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

func TestQueryProblems(t *testing.T) {
	s := fakeKodi(t, videoPlayer, `{}`, 1)
	if _, err := (&Reader{}).Query(context.Background(), s.URL, "kodi", "wrong"); !errors.Is(err, ErrPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	notKodi := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>hello</html>")) }))
	defer notKodi.Close()
	if _, err := (&Reader{}).Query(context.Background(), notKodi.URL, "kodi", "secret"); !errors.Is(err, ErrNotKodi) {
		t.Fatalf("not Kodi: %v", err)
	}
}

func TestBase(t *testing.T) {
	for in, want := range map[string]string{
		"127.0.0.1:8080":                 "http://127.0.0.1:8080",
		" http://192.168.1.30:8080/ ":    "http://192.168.1.30:8080",
		"http://kodi.local:8080/jsonrpc": "http://kodi.local:8080",
	} {
		if got := Base(in); got != want {
			t.Errorf("Base(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEventAddress(t *testing.T) {
	for in, want := range map[string]string{
		"127.0.0.1:8080":            "127.0.0.1:9090",
		"http://192.168.1.30:8080/": "192.168.1.30:9090",
		"kodi.local:8080/jsonrpc":   "kodi.local:9090",
		"http://[fd00::5]:8080":     "[fd00::5]:9090",
		"":                          "",
	} {
		if got := EventAddress(in); got != want {
			t.Errorf("EventAddress(%q) = %q; want %q", in, got, want)
		}
	}
}

// A notification that never ends is not buffered without limit: Watch returns an error instead.
func TestWatchBoundsANotification(t *testing.T) {
	kodi, ours := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- Watch(ours, func() {}) }()
	go func() {
		kodi.Write([]byte(`{"jsonrpc":"2.0","method":"Player.OnPlay","params":{"pad":"`))
		chunk := []byte(strings.Repeat("x", 64<<10))
		for i := 0; i < 40; i++ { // 2.5 MiB inside one string
			if _, err := kodi.Write(chunk); err != nil {
				return
			}
		}
		kodi.Close()
	}()
	select {
	case err := <-done:
		if !errors.Is(err, errTooLarge) {
			t.Fatalf("got %v; want the too-large error", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Watch keeps buffering a notification that never ends")
	}
	kodi.Close()
}

// Watch reports play, pause, seek and stop notifications, which Kodi sends back to back, and returns at the end.
func TestWatch(t *testing.T) {
	kodi, ours := net.Pipe()
	var changes atomic.Int32
	done := make(chan error, 1)
	go func() { done <- Watch(ours, func() { changes.Add(1) }) }()
	go func() {
		kodi.Write([]byte(`{"jsonrpc":"2.0","method":"Player.OnPause","params":{"data":{"player":{"playerid":1}},"sender":"xbmc"}}` +
			`{"jsonrpc":"2.0","method":"Application.OnVolumeChanged","params":{"data":{"volume":50}}}` +
			`{"jsonrpc":"2.0","method":"Player.OnResume","params":{}}` + "\n" +
			`{"jsonrpc":"2.0","method":"Player.OnSeek","params":{}}{"jsonrpc":"2.0","method":"Player.OnStop","params":{}}`))
		kodi.Close()
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Watch did not return after Kodi closed")
	}
	if n := changes.Load(); n != 4 {
		t.Fatalf("%d changes reported; want 4", n)
	}
}
