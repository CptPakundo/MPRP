package engine_test

import (
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"

	"github.com/CptPakundo/MPRP/internal/engine"

	"github.com/CptPakundo/MPRP/internal/pipe/pipetest"
)

// The engine writes its log lines and calls back only once its lock is released (development.md, The engine's state,
// rule 9). These tests pin what the other tests leave open: a line held back while the lock is held is written before
// Discord is asked, on every way out of a check, and a callback may ask the engine.

// The line naming the player is written before Discord is asked to clear: Discord can take seconds to answer, and the
// log must not wait for it.
func TestPlayerLineComesBeforeDiscordIsAsked(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d, l := setup(t)
		m.set(sampleEpisode)
		e.Start()
		eventually(t, "shown", func() bool { return len(d.showing()) == 1 && e.Status().NowPlaying != nil })
		d.set(func(d *disc) { d.slow = time.Second }) // Discord applies the clear at once and answers a second later
		// in one answer, another player of the family answers, with nothing playing: one check notes both
		m.set(func(m *mpc) { m.title, m.state = "MPC-BE 1.0", 0 })
		eventually(t, "cleared", func() bool { return len(d.showing()) == 0 })
		if !l.hasLine("INFO MPC-BE detected.") {
			t.Fatalf("Discord got the clear before the player found was logged:\n%s", strings.Join(l.list(), "\n"))
		}
	})
}

// A player found by a check that ends in the pause limit's clear is logged: when nothing is up any more, and when
// Discord is asked again.
func TestPlayerLineWhilePausedLong(t *testing.T) {
	t.Parallel()

	t.Run("nothing up", func(t *testing.T) {
		t.Parallel()
		inBubble(t, func(t *testing.T) {
			e, m, d, l := pauseSetupLogs(t)
			pauseUntilCleared(t, e, m, d)
			m.set(func(m *mpc) { m.title = "MPC-BE 1.0" }) // the same file, still paused
			waitLine(t, l, "INFO MPC-BE detected.")
		})
	})

	t.Run("Discord asked again", func(t *testing.T) {
		t.Parallel()
		inBubble(t, func(t *testing.T) {
			e, m, d, l := pauseSetupLogs(t)
			d.set(func(d *disc) { d.failClears = true }) // the status stays up, so every check asks Discord again
			pause(t, m, d)
			eventually(t, "a clear that failed", func() bool { return l.has("did not take the clearing") })
			m.set(func(m *mpc) { m.title = "MPC-BE 1.0" })
			waitLine(t, l, "INFO MPC-BE detected.")
			if e.Status().PauseCleared {
				t.Fatal("the clear was booked although Discord did not take it")
			}
		})
	})
}

// pauseSetupLogs is pauseSetup with a pause limit of one (shortened) minute, and the log.
func pauseSetupLogs(t *testing.T) (*engine.Engine, *mpc, *disc, *logs) {
	e, m, d, l := setup(t)
	cfg := e.Config()
	cfg.PauseClearMinutes = 1
	e.ApplySettings(cfg)
	e.Start()
	eventually(t, "playing update", func() bool { return len(d.list()) >= 1 })
	return e, m, d, l
}

// OnRest is called with the engine's lock released: it may ask the engine (the window's Status) without hanging.
func TestOnRestMayAskTheEngine(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		path := pipetest.Path(t) // no Discord there: the engine rests
		cfg := core.DefaultConfig()
		cfg.PollInterval, cfg.ShowArtwork = int(testPoll/time.Millisecond), false
		var e *engine.Engine
		var called, blocked atomic.Bool
		onRest := func() {
			done := make(chan struct{})
			go func() { e.Status(); close(done) }()
			select {
			case <-done:
			case <-time.After(2 * time.Second): // the lock is still held: give up, so that the test fails instead of hanging
				blocked.Store(true)
			}
			called.Store(true)
		}
		e = engine.New(cfg, engine.Options{HTTPClient: clientFor(t), Pipes: noPipes, MPRIS: noMPRIS, PotPlayer: noPotPlayer, KodiEvents: noKodiEvents,
			Log: (&logs{}).add, DiscordPaths: []string{path}, CacheFile: filepath.Join(t.TempDir(), "c.json"), MinPoll: testPoll,
			MayRest: func() bool { return true }, OnRest: onRest})
		t.Cleanup(e.Stop)
		e.Start()
		eventually(t, "OnRest called", called.Load)
		if blocked.Load() {
			t.Fatal("OnRest was called with the engine's lock held")
		}
	})
}
