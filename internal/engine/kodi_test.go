package engine_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"

	"testing"

	"github.com/CptPakundo/MPRP/internal/core"

	"github.com/CptPakundo/MPRP/internal/engine"
)

// newFakeKodi is Kodi's JSON-RPC web server (user kodi, password secret) with one active player and the item it plays.
func newFakeKodi(t *testing.T, players string, speed int, item func() string) *httptest.Server {
	s := newMemServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "kodi" || p != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		result := map[string]string{
			"Player.GetActivePlayers": players,
			"Player.GetItem":          `{"item":` + item() + `}`,
			"Player.GetProperties":    `{"speed":` + strconv.Itoa(speed) + `,"time":{"hours":0,"minutes":10,"seconds":0,"milliseconds":0},"totaltime":{"hours":0,"minutes":24,"seconds":0,"milliseconds":0}}`,
		}[req.Method]
		w.Write([]byte(`{"id":1,"jsonrpc":"2.0","result":` + result + `}`))
	}))
	t.Cleanup(s.Close)
	return s
}

// fixed is an item that never changes.
func fixed(item string) func() string { return func() string { return item } }

const (
	kodiVideoPlayer = `[{"playerid":1,"playertype":"internal","type":"video"}]`
	kodiEpisode     = `{"type":"episode","label":"Episode title","title":"Episode title","showtitle":"Sample Show","season":1,"episode":2,"year":2020,"file":"/storage/shows/Sample Show/S01E02.mkv"}`
)

func withKodi(address, password string) testMod {
	return func(cfg *core.Config, _ *engine.Options) { cfg.KodiAddress, cfg.KodiPassword = address, password }
}

func TestKodiPlayback(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		k := newFakeKodi(t, kodiVideoPlayer, 1, fixed(kodiEpisode))
		e, d, l := newTestEngine(t, withPort(deadPort(t)), withKodi(k.URL, "secret"))
		e.Start()
		eventually(t, "Kodi shown", func() bool { s := e.Status(); return s.Player == "Kodi" && s.NowPlaying != nil })
		if np := *e.Status().NowPlaying; !strings.Contains(np, "Sample Show") || !strings.Contains(np, "S01E02") {
			t.Errorf("now playing %q", np)
		}
		if !l.has("Kodi's web server") || !l.has("Kodi detected.") {
			t.Error("the log should name Kodi")
		}
		eventually(t, "sent", func() bool {
			a := lastActivity(d)
			return a != nil && a["name"] == "Sample Show" && a["details"] == "Episode title"
		})
	})
}

const kodiAudioPlayer = `[{"playerid":0,"playertype":"internal","type":"audio"}]`

// A song on a share this computer cannot open is shown with the words Kodi gives: title as the name, the artists
// and the album under it. A song with no music ending (radio, an add-on) is a song all the same: "Listening to", not
// looked up as a video.
func TestKodiSongUsesKodisWords(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"smb://nas/music/01 - Track.mp3", "https://radio.example/stream"} {
		inBubble(t, func(t *testing.T) {
			k := newFakeKodi(t, kodiAudioPlayer, 1, fixed(`{"type":"song","label":"x","title":"Sample Song","artist":["Artist One","Artist Two"],"album":"Sample Album","file":"`+file+`"}`))
			e, d, _ := newTestEngine(t, withPort(deadPort(t)), withKodi(k.URL, "secret"))
			e.Start()
			eventually(t, file+" shown with Kodi's words", func() bool {
				a := lastActivity(d)
				return a != nil && a["type"] == float64(2) && a["name"] == "Sample Song" && a["details"] == "Artist One, Artist Two" && a["state"] == "Sample Album"
			})
		})
	}
}

// Radio: the address stays, the song changes, and the status follows. (Paused, so that nothing but the song can be what
// makes the status due again.)
func TestKodiRadioShowsTheNextSong(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		var song atomic.Value
		song.Store("One")
		k := newFakeKodi(t, kodiAudioPlayer, 0, func() string {
			return `{"type":"song","label":"x","title":"Sample Song ` + song.Load().(string) + `","artist":["Sample Artist"],"file":"https://radio.example/stream"}`
		})
		e, d, _ := newTestEngine(t, withPort(deadPort(t)), withKodi(k.URL, "secret"))
		e.Start()
		eventually(t, "the first song", func() bool { a := lastActivity(d); return a != nil && a["name"] == "Sample Song One" })
		song.Store("Two")
		eventually(t, "the next song", func() bool { a := lastActivity(d); return a != nil && a["name"] == "Sample Song Two" })
	})
}

// An artist on the Never show list is hidden when Kodi says it too.
func TestKodiListedArtistShowsNothing(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		k := newFakeKodi(t, kodiAudioPlayer, 1, fixed(`{"type":"song","label":"x","title":"Sample Song","artist":["Artist One","Secret Artist"],"file":"smb://nas/music/01 - Track.mp3"}`))
		e, d, _ := newTestEngine(t, withPort(deadPort(t)), withKodi(k.URL, "secret"), func(c *core.Config, _ *engine.Options) { c.HideFiles = []string{"Secret Artist"} })
		e.Start()
		eventually(t, "hidden", func() bool { return e.Status().Hidden })
		if lastActivity(d) != nil {
			t.Error("a status was sent")
		}
	})
}

// With "Show songs" off, a song or a radio channel Kodi plays shows nothing.
func TestKodiMusicShowsNothingWhenSongsAreOff(t *testing.T) {
	t.Parallel()
	for _, item := range []string{
		`{"type":"song","label":"x","title":"Sample Song","artist":["Sample Artist"],"file":"smb://nas/music/01 - Track.mp3"}`,
		`{"type":"channel","label":"Sample Radio","title":"Sample Radio","file":"pvr://channels/radio/All channels/pvr.sample_1.pvr"}`,
	} {
		inBubble(t, func(t *testing.T) {
			k := newFakeKodi(t, kodiAudioPlayer, 1, fixed(item))
			e, d, _ := newTestEngine(t, withPort(deadPort(t)), withKodi(k.URL, "secret"), func(c *core.Config, _ *engine.Options) { c.ShowSongs = false })
			e.Start()
			eventually(t, "hidden", func() bool { return e.Status().Hidden })
			if lastActivity(d) != nil {
				t.Error("a status was sent")
			}
		})
	}
}
