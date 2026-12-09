package engine_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"

	"github.com/CptPakundo/MPRP/internal/engine"
)

// The log lines no other test pins in full: the window's Log tab and every bug report show them as they are, so a
// change of wording (or of a line's level) must be one on purpose. Each line is compared byte for byte, level
// included.

// hasLine reports whether the log holds exactly this line ("LEVEL message").
func (l *logs) hasLine(line string) bool { return slices.Contains(l.list(), line) }

// indexOf is the position of the first log line that contains sub (-1: none).
func (l *logs) indexOf(sub string) int {
	return slices.IndexFunc(l.list(), func(s string) bool { return strings.Contains(s, sub) })
}

// waitLine waits for the exact line, and shows the log when it does not come.
func waitLine(t *testing.T, l *logs, line string) {
	t.Helper()
	start := time.Now()
	for time.Since(start) < 6*time.Second {
		if l.hasLine(line) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the log has no line %q:\n%s", line, strings.Join(l.list(), "\n"))
}

// sampleEpisode makes the fake player play a made-up episode.
func sampleEpisode(m *mpc) {
	m.file, m.filepath = "Sample.Show.S01E02.mkv", `C:\TV\Sample Show\Season 1\Sample.Show.S01E02.mkv`
}

func TestLogLinesOfTheCheck(t *testing.T) {
	t.Parallel()

	t.Run("dont-show clear", func(t *testing.T) {
		t.Parallel()
		inBubble(t, func(t *testing.T) {
			e, m, d, l := setup(t)
			m.set(sampleEpisode)
			e.Start()
			eventually(t, "shown", func() bool { return len(d.showing()) == 1 && e.Status().NowPlaying != nil })
			cfg := e.Config()
			cfg.HideFiles = []string{"Sample Show"}
			e.ApplySettings(cfg)
			waitLine(t, l, "INFO This file is on your don't-show list - status cleared.")
		})
	})

	t.Run("paused long", func(t *testing.T) {
		t.Parallel()
		inBubble(t, func(t *testing.T) {
			e, m, d, l := setup(t) // a "minute" lasts 300 ms
			m.set(sampleEpisode)
			cfg := e.Config()
			cfg.PauseClearMinutes = 2
			e.ApplySettings(cfg)
			e.Start()
			eventually(t, "shown", func() bool { return len(d.showing()) == 1 })
			m.set(func(m *mpc) { m.state = 1 })
			waitLine(t, l, "INFO Paused for 2 min - status cleared (it returns when you resume).")
		})
	})

	t.Run("paused, no artwork", func(t *testing.T) {
		t.Parallel()
		inBubble(t, func(t *testing.T) {
			e, m, _, l := setup(t) // covers are off: no " [artwork]"
			m.set(sampleEpisode)
			e.Start()
			waitLine(t, l, `INFO Playing: Sample Show - S01E02 (MPC-HC: "Sample.Show.S01E02.mkv")`)
			m.set(func(m *mpc) { m.state = 1 })
			waitLine(t, l, `INFO Paused: Sample Show - S01E02 (MPC-HC: "Sample.Show.S01E02.mkv")`)
		})
	})

	t.Run("paused, title hidden", func(t *testing.T) {
		t.Parallel()
		inBubble(t, func(t *testing.T) {
			m := newMPC(t)
			m.set(sampleEpisode)
			e, _, l := newTestEngine(t, withPort(m.port), func(cfg *core.Config, _ *engine.Options) { cfg.HideTitle = true })
			e.Start()
			waitLine(t, l, "INFO Playing: (title hidden)")
			m.set(func(m *mpc) { m.state = 1 })
			waitLine(t, l, "INFO Paused: (title hidden)")
		})
	})

	t.Run("refused button", func(t *testing.T) {
		t.Parallel()
		inBubble(t, func(t *testing.T) {
			e, d, l := linkSetup(t, nil) // a movie the fake catalog knows: a cover, and a button to its page
			d.set(func(d *disc) { d.rejectButtons = true })
			e.Start()
			waitLine(t, l, "WARN Discord rejected the button; sent this title without it.")
			waitLine(t, l, `INFO Playing: Sample Movie (2020) [artwork] (MPC-HC: "Sample.Movie.2020.1080p.mkv")`)
			if a := lastActivity(d); a == nil || a["buttons"] != nil || a["type"] != float64(3) {
				t.Fatalf("the title goes out as Watching, without its button: %v", a)
			}
		})
	})

	t.Run("another Discord application", func(t *testing.T) {
		t.Parallel()
		inBubble(t, func(t *testing.T) {
			e, _, d, l := setup(t)
			e.Start()
			eventually(t, "connected", func() bool { return e.Status().Discord == "connected" && len(d.showing()) == 1 })
			cfg := e.Config()
			cfg.ClientID = "123456789012345678"
			e.ApplySettings(cfg)
			waitLine(t, l, "INFO Settings changed. Connecting to Discord again.")
		})
	})

	t.Run("lost connection", func(t *testing.T) {
		t.Parallel()
		inBubble(t, func(t *testing.T) {
			e, _, d, l := setup(t)
			e.Start()
			eventually(t, "shown", func() bool { return len(d.showing()) == 1 })
			dropConnections(d)
			waitLine(t, l, "WARN Lost connection to Discord. Will reconnect when needed.")
		})
	})
}

// The lines one check writes come in the order of what it did: the player it found before what it then did with
// Discord. A change that holds log lines back while e.mu is held (and writes them later) must keep that order.
func TestLogOrderOfOneCheck(t *testing.T) {
	t.Parallel()

	t.Run("player before the clear", func(t *testing.T) {
		t.Parallel()
		inBubble(t, func(t *testing.T) {
			e, m, d, l := setup(t)
			m.set(sampleEpisode)
			e.Start()
			eventually(t, "shown", func() bool { return len(d.showing()) == 1 && e.Status().NowPlaying != nil })
			// in one answer, another player of the family answers, with nothing playing: one check notes both
			m.set(func(m *mpc) { m.title, m.state = "MPC-BE 1.0", 0 })
			eventually(t, "cleared", func() bool { return l.has("Nothing playing - status cleared.") })
			found, cleared := l.indexOf("INFO MPC-BE detected."), l.indexOf("INFO Nothing playing - status cleared.")
			if found < 0 || found > cleared {
				t.Fatalf("the player found must be logged before the clear it led to:\n%s", strings.Join(l.list(), "\n"))
			}
		})
	})

	t.Run("screen share before the status", func(t *testing.T) {
		t.Parallel()
		inBubble(t, func(t *testing.T) {
			m := newMPC(t)
			m.set(sampleEpisode)
			e, _, l := newTestEngine(t, withPort(m.port), func(_ *core.Config, o *engine.Options) {
				o.Sharing = func() bool { return true } // a stream from the start: the first status goes out in its form
			})
			e.Start()
			eventually(t, "shown", func() bool { return l.has("Playing: ") })
			began, playing := l.indexOf("INFO Discord's screen share began: "), l.indexOf("INFO Playing: ")
			if began < 0 || began > playing {
				t.Fatalf("the stream must be logged before the status sent for it:\n%s", strings.Join(l.list(), "\n"))
			}
		})
	})
}

// A stop and a start leave nothing of the last run in the window: no player, no title, no preview, no pause, no error.
// The first check of the new run is held back (the fake player waits), so this is what start itself leaves.
func TestStatusAfterRestartIsFresh(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d, l := setup(t)
		m.set(sampleEpisode)
		e.Start()
		eventually(t, "shown", func() bool { return len(d.showing()) == 1 && e.Status().NowPlaying != nil })
		m.set(func(m *mpc) { m.state = 1 })
		eventually(t, "paused", func() bool { s := e.Status(); return s.Paused && s.Preview != nil })
		d.set(func(d *disc) { d.rejectAll = true })
		m.set(func(m *mpc) { m.pos += 600000 }) // a seek: the status goes out, and Discord refuses it
		eventually(t, "an error", func() bool { return e.Status().LastError != nil })
		before := e.Status()
		if before.Player == "" || before.NowPlaying == nil || before.Preview == nil || !before.Paused || before.LastError == nil {
			t.Fatalf("the run to restart shows too little to prove anything: %+v", before)
		}

		m.mu.Lock() // the new run's first check waits for the player until this is let go
		e.Stop()
		e.Start()
		s := e.Status()
		m.mu.Unlock()
		if !s.Running || s.Discord != "standby" || s.Player != "" || s.PlayerAnswers || s.NowPlaying != nil ||
			s.Paused || s.PauseCleared || s.Hidden || s.Preview != nil || s.LastError != nil || s.DiscordProblem != "" ||
			s.Hint != "" || s.Resting || s.Why != nil || s.Match != nil {
			t.Fatalf("after a restart the window shows what the last run left: %+v\n%s", s, strings.Join(l.list(), "\n"))
		}
	})
}
