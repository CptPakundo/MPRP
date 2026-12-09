package engine_test

import (
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/engine"
)

// A start forgets the last run's stream form: a run that ended while Discord shared the screen does not make the next
// one log that the stream ended (start resets the check's live).
func TestRestartForgetsTheStreamForm(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		var sharing atomic.Bool
		sharing.Store(true)
		m := newMPC(t)
		e, d, l := newTestEngine(t, withPort(m.port), func(_ *core.Config, o *engine.Options) { o.Sharing = sharing.Load })
		e.Start()
		eventually(t, "the Playing status while the screen is shared", func() bool {
			s := d.showing()
			return len(s) == 1 && s[0]["type"] == nil && l.has("screen share began")
		})
		e.Stop()
		sharing.Store(false)
		e.Start()
		eventually(t, "the Watching status after the restart", func() bool {
			s := d.showing()
			return len(s) == 1 && s[0]["type"] == float64(3)
		})
		if l.has("screen share ended") {
			t.Errorf("the new run logged the end of the last run's stream:\n%v", l.list())
		}
	})
}

// A start forgets the last run's title rechecks: an episode shown without its title is asked about again in the new
// run as in the first (start resets the check's recheck).
func TestRestartAsksAgainForTheTitle(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		m := newMPC(t)
		e, d, _ := newTestEngine(t, withPort(m.port), shortPause, func(_ *core.Config, o *engine.Options) { o.RecheckAfter = []float64{1, 1, 1} })
		cfg := e.Config()
		cfg.ShowArtwork, cfg.ArtworkWaitMs = true, 50
		e.EditConfig(func(c *core.Config) { *c = cfg })
		e.EditOptions(func(o *engine.Options) { o.HTTPClient = &http.Client{Transport: newFailingCatalogs(t)} })
		m.set(func(m *mpc) { m.file = "Sample.Show.S01E02.mkv"; m.filepath = `C:\Videos\Sample.Show.S01E02.mkv` })
		advance(t, m)
		sent := func() int { return len(d.list()) }
		for _, run := range []string{"the first run", "the run after a restart"} {
			e.Start()
			eventually(t, run+": shown", func() bool { return len(d.showing()) == 1 && !isClear(d) })
			first := sent()
			eventually(t, run+": asked again three times", func() bool { return sent() >= first+3 })
			e.Stop()
		}
	})
}

// A check that asked the players under the settings before a change books nothing: the change's status goes out with
// the new settings (a check that booked its answer would use up the resend that ApplySettings asks for, and its own
// send is let go, so the title would stay up).
func TestSettingsChangedDuringACheckGoOut(t *testing.T) {
	t.Parallel()
	e, m, d, _ := setup(t)
	m.set(sampleEpisode)
	advance(t, m)
	e.Start()
	eventually(t, "the title shown", func() bool {
		s := d.showing()
		return len(s) == 1 && s[0]["name"] == "Sample Show"
	})
	m.mu.Lock() // the next check waits for the player until this is let go
	time.Sleep(4 * testPoll)
	cfg := e.Config()
	cfg.HideTitle = true
	e.ApplySettings(cfg)
	m.mu.Unlock()
	eventually(t, "the hidden title", func() bool {
		s := d.showing()
		return len(s) == 1 && s[0]["name"] == nil && s[0]["details"] == "Watching a video"
	})
}

// advance moves the fake player's position on as a real player's moves while it plays, until the test ends: a fake
// that stands still reads as a seek after a few seconds (a send of its own).
func advance(t *testing.T, m *mpc) {
	stop, begun := make(chan struct{}), time.Now()
	t.Cleanup(func() { close(stop) })
	go func() {
		for {
			m.set(func(m *mpc) { m.pos = 60000 + int(time.Since(begun).Milliseconds()) })
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
}

// A status that is up is cleared at once when the player goes, also when an earlier clear was a moment ago: the wait
// between quiet clears (reclearEvery) is only for clears while nothing is shown.
func TestStatusUpIsClearedAtOnceAfterAnEarlierClear(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		const cleared = "Nothing playing - status cleared."
		m := newMPC(t)
		e, d, l := newTestEngine(t, withPort(m.port), func(_ *core.Config, o *engine.Options) { o.ReclearEvery = time.Hour })
		advance(t, m)
		e.Start()
		for i, round := range []string{"first", "second"} {
			eventually(t, round+": shown", func() bool { return e.Status().NowPlaying != nil && len(d.showing()) == 1 })
			n := len(d.list())
			m.set(func(m *mpc) { m.down = true })
			eventually(t, round+": cleared", func() bool { return clears(d, n) >= 1 && len(d.showing()) == 0 && l.count(cleared) == i+1 })
			m.set(func(m *mpc) { m.down = false })
		}
		if n := l.count(cleared); n != 2 {
			t.Errorf("logged the clear %d times, want 2:\n%v", n, l.list())
		}
	})
}
