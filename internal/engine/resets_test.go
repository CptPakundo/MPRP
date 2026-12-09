package engine_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"

	"github.com/CptPakundo/MPRP/internal/engine"
)

// The resets of the link mode and the send wait, each where it is reset and only there (development.md "The
// engine's state", rules 5 and 6).

// linkedMovie plays a movie a fake Cinemeta knows (so the status carries links), with the player returned.
func linkedMovie(t *testing.T) (*engine.Engine, *mpc, *disc, *logs) {
	cat := newMemServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/catalog/movie/") {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"metas":[{"name":"Sample Movie","releaseInfo":"2020","poster":"https://img.example/poster.jpg","imdb_id":"tt0000001"}]}`)
	}))
	t.Cleanup(cat.Close)
	m := newMPC(t)
	m.file, m.filepath = "Sample.Movie.2020.1080p.mkv", `C:\Movies\Sample.Movie.2020.1080p.mkv`
	e, d, l := newTestEngine(t, withPort(m.port), func(cfg *core.Config, _ *engine.Options) {
		cfg.ShowArtwork = true
		cfg.ArtworkSources, cfg.AnimeSources, cfg.CinemetaBase = []string{"cinemeta"}, []string{}, cat.URL
		cfg.RichInfo, cfg.EpisodeTitles = false, false
	})
	return e, m, d, l
}

// Links Discord refused for one file are tried again for the next one.
func TestRefusedLinksDoNotCostTheNextFile(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d, l := linkedMovie(t)
		d.set(func(d *disc) { d.rejectLinks = true })
		e.Start()
		eventually(t, "links refused", func() bool { return l.has("Sending them without links") })
		eventually(t, "sent without links", func() bool {
			a := lastActivity(d)
			return a != nil && a["details_url"] == nil && a["type"] == float64(3)
		})
		d.set(func(d *disc) { d.rejectLinks = false })
		m.set(func(m *mpc) {
			m.file, m.filepath = "Sample.Movie.2020.720p.mkv", `C:\Movies\Sample.Movie.2020.720p.mkv`
		})
		eventually(t, "the next file with its links", func() bool {
			return lastActivity(d)["details_url"] == "https://www.imdb.com/title/tt0000001/"
		})
		if _, noLinks := e.LinkModes(); noLinks {
			t.Errorf("the next file is still sent without links")
		}
	})
}

// A new Discord application (clientId) is sent the full status again, also for the file that plays: what the old
// one refused says nothing about the new one.
func TestNewDiscordApplicationTriesTheFullStatusAgain(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, _, d, l := setup(t)
		d.set(func(d *disc) { d.reject = true })
		e.Start()
		eventually(t, "the basic status", func() bool {
			s := d.showing()
			return l.has("Falling back to basic mode") && len(s) == 1 && s[0]["type"] == nil
		})
		d.set(func(d *disc) { d.reject = false })
		cfg := e.Config()
		cfg.ClientID = "123456789012345678"
		e.ApplySettings(cfg)
		eventually(t, "the same file as a Watching activity on the new connection", func() bool {
			s := d.showing()
			return len(d.handshakes()) == 2 && len(s) == 1 && s[0]["type"] == float64(3)
		})
		if basic, _ := e.LinkModes(); basic {
			t.Errorf("still in basic mode after the new application")
		}
	})
}

// For the file that plays, what Discord refused once is not asked again: the next status of that file goes straight
// to the basic one.
func TestRefusedModeHoldsForTheSameFile(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d, l := setup(t)
		d.set(func(d *disc) { d.reject = true })
		e.Start()
		eventually(t, "the basic status", func() bool {
			s := d.showing()
			return l.has("Falling back to basic mode") && len(s) == 1 && s[0]["type"] == nil
		})
		full := func() (n int) { // the full (Watching) statuses Discord was asked to show
			for _, a := range d.list() {
				if act, _ := a["activity"].(map[string]any); act != nil && act["type"] != nil {
					n++
				}
			}
			return n
		}
		before, n := full(), sends(d)
		m.set(func(m *mpc) { m.state = 1 }) // paused: the same file goes out again
		eventually(t, "the paused status of the same file", func() bool { return sends(d) > n && e.Status().Paused })
		time.Sleep(4 * testPoll)
		if got := full(); got != before {
			t.Errorf("the full status was tried %d more times for the same file after Discord refused it", got-before)
		}
		if basic, _ := e.LinkModes(); !basic {
			t.Errorf("the basic mode was not kept for the same file")
		}
	})
}

// sends counts the statuses sent to the fake Discord (a clear carries none: a player missing a check under load may
// cause one, and that is no send).
func sends(d *disc) (n int) {
	for _, a := range d.list() {
		if a["activity"] != nil {
			n++
		}
	}
	return n
}

// A settings change that does not reach Discord does not cut short the wait after a status Discord did not take.
func TestSettingsChangeKeepsTheSendWait(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		m := newMPC(t)
		e, d, l := newTestEngine(t, withPort(m.port), func(_ *core.Config, o *engine.Options) { o.RetryAfter = 80 * testPoll })
		d.set(func(d *disc) { d.rejectAll = true })
		e.Start()
		eventually(t, "a first refusal", func() bool { return l.has("Failed to update the status") })
		n := sends(d)
		d.set(func(d *disc) { d.rejectAll = false })
		cfg := e.Config()
		cfg.TitleAsName = !cfg.TitleAsName // reach "check": the status is only sent again
		e.ApplySettings(cfg)
		// 20 checks pass, well within the wait (80 checks)
		time.Sleep(20 * testPoll)
		if got := sends(d); got != n {
			t.Errorf("%d statuses sent during the wait after a settings change (want none)", got-n)
		}
		eventually(t, "the status once the wait is over", func() bool {
			s := e.Status()
			return s.NowPlaying != nil && s.LastError == nil
		})
	})
}
