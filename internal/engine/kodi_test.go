package engine_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"

	"testing"

	"github.com/CptPakundo/MPRP/internal/core"

	"github.com/CptPakundo/MPRP/internal/engine"
)

// newFakeKodi is Kodi's JSON-RPC web server (user kodi, password secret) with one active player and the item it plays.
func newFakeKodi(t *testing.T, players, item string) *httptest.Server {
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
			"Player.GetItem":          `{"item":` + item + `}`,
			"Player.GetProperties":    `{"speed":1,"time":{"hours":0,"minutes":10,"seconds":0,"milliseconds":0},"totaltime":{"hours":0,"minutes":24,"seconds":0,"milliseconds":0}}`,
		}[req.Method]
		w.Write([]byte(`{"id":1,"jsonrpc":"2.0","result":` + result + `}`))
	}))
	t.Cleanup(s.Close)
	return s
}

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
		k := newFakeKodi(t, kodiVideoPlayer, kodiEpisode)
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

// A song on a share this computer cannot open is shown with the words Kodi gives: title as the name, the artists
// and the album under it.
func TestKodiSongUsesKodisWords(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		k := newFakeKodi(t, `[{"playerid":0,"playertype":"internal","type":"audio"}]`,
			`{"type":"song","label":"x","title":"Sample Song","artist":["Artist One","Artist Two"],"album":"Sample Album","file":"smb://nas/music/01 - Track.mp3"}`)
		e, d, _ := newTestEngine(t, withPort(deadPort(t)), withKodi(k.URL, "secret"))
		e.Start()
		eventually(t, "the song shown with Kodi's words", func() bool {
			a := lastActivity(d)
			return a != nil && a["type"] == float64(2) && a["name"] == "Sample Song" && a["details"] == "Artist One, Artist Two" && a["state"] == "Sample Album"
		})
	})
}
