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

// The resets of the engine's run state: the table of what each place resets (TestResetTable), and the link mode and
// the send wait, each reset where it is and only there (development.md "The engine's state", rules 5 and 6).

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

// resetTable is what each place that resets the engine's run state does to each field today (development.md "The
// engine's state"): kept, reset (to its zero value) or new (another value), in the columns of engine.ResetSites:
//
//	start, stop, rest (its start), players (a settings change that reaches them), discord (one that reaches it),
//	idle (the check's clear when nothing plays), lost (a lost Discord connection), login (one that worked)
//
// Kept on purpose: the counters (discord and settings generation), never reset; the stats' video (a video counts
// once); over a stop, the Discord failure notes (until the next start) and the last error (Status shows it while
// stopped). Recorded as they are, though no reason is written down: why and match are read only while now playing is
// set; the check's bar text is compared with the next one, and a new run sends anyway (its prev is reset); start
// keeps the pause flag, which the stop before it reset. match is reset nowhere.
var resetTable = map[string]string{
	//                         start stop  rest  play  disc  idle  lost  login
	"run":                    "new   reset kept  kept  kept  kept  kept  kept",
	"discord connection":     "kept  reset kept  kept  reset kept  reset new",
	"discord ready":          "kept  reset kept  kept  reset kept  reset new",
	"discord connecting":     "kept  reset kept  kept  reset kept  kept  reset",
	"discord failure logged": "reset kept  kept  kept  reset kept  kept  reset",
	"discord refused":        "reset kept  kept  kept  reset kept  kept  reset",
	"discord generation":     "kept  kept  kept  kept  new   kept  kept  kept",
	"link mode file":         "reset kept  kept  kept  reset kept  kept  kept",
	"link mode basic":        "reset kept  kept  kept  reset kept  kept  kept",
	"link mode no links":     "reset kept  kept  kept  reset kept  kept  kept",
	"send failures":          "reset kept  kept  kept  reset kept  kept  reset",
	"send wait until":        "reset kept  kept  kept  reset kept  kept  reset",
	"status up":              "reset reset reset kept  reset reset reset kept",
	"idle cleared at":        "reset kept  kept  kept  kept  kept  kept  kept",
	"idle clear stuck":       "reset kept  kept  kept  kept  kept  kept  kept",
	"cover finder":           "new   kept  kept  kept  kept  kept  kept  kept",
	"check player":           "reset kept  reset kept  kept  kept  kept  kept",
	"check missed":           "reset kept  kept  kept  kept  kept  kept  kept",
	"check live":             "reset kept  kept  kept  kept  kept  kept  kept",
	"check prev":             "reset reset reset kept  kept  reset kept  kept",
	"check resend":           "reset reset kept  new   new   reset kept  new",
	"check bar shown":        "kept  kept  kept  kept  kept  kept  kept  kept",
	"pause paused":           "kept  reset reset kept  kept  reset kept  kept",
	"pause since":            "reset reset reset kept  kept  reset kept  kept",
	"pause cleared":          "reset reset reset kept  kept  reset kept  kept",
	"recheck file":           "reset kept  kept  kept  kept  kept  kept  kept",
	"recheck at":             "reset kept  kept  kept  kept  kept  kept  kept",
	"recheck tries":          "reset kept  kept  kept  kept  kept  kept  kept",
	"web player problem":     "reset kept  reset reset kept  kept  kept  kept",
	"remotes":                "reset reset reset reset kept  kept  kept  kept",
	"remotes stop":           "reset reset reset reset kept  kept  kept  kept",
	"player watch stop":      "new   reset kept  new   kept  kept  kept  kept",
	"share watch stop":       "new   reset kept  kept  kept  kept  kept  kept",
	"settings generation":    "kept  kept  kept  new   new   kept  kept  kept",
	"resting":                "reset reset new   kept  kept  kept  kept  kept",
	"now playing":            "reset reset reset kept  kept  reset kept  kept",
	"why":                    "reset kept  kept  kept  kept  kept  kept  kept",
	"match":                  "kept  kept  kept  kept  kept  kept  kept  kept",
	"preview":                "reset reset reset kept  reset reset reset kept",
	"last error":             "reset kept  kept  kept  kept  reset kept  reset",
	"hidden":                 "reset reset reset kept  kept  reset kept  kept",
	"stats tick":             "kept  reset reset kept  kept  kept  kept  kept",
	"stats video":            "kept  kept  kept  kept  kept  kept  kept  kept",
	"stats video found":      "kept  kept  kept  kept  kept  kept  kept  kept",
}

// Start, stop, rest, a settings change and the other places that reset the run state reset exactly what they did:
// a field that is no longer reset can bring back a stale status, and one reset where it was kept loses what the
// window shows.
func TestResetTable(t *testing.T) {
	t.Parallel()
	got := engine.ResetOutcomes()
	for name, row := range resetTable {
		want := strings.Fields(row)
		if len(want) != len(engine.ResetSites) {
			t.Fatalf("%s: %d columns, want %d", name, len(want), len(engine.ResetSites))
		}
		g, ok := got[name]
		if !ok {
			t.Errorf("%s: not a field of the table (export_test.go)", name)
			continue
		}
		for i, site := range engine.ResetSites {
			if g[i] != want[i] {
				t.Errorf("%s at %s: %s, want %s", name, site, g[i], want[i])
			}
		}
	}
	for name := range got {
		if _, ok := resetTable[name]; !ok {
			t.Errorf("%s: missing from the table", name)
		}
	}
}
