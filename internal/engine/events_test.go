package engine_test

import (
	"strings"

	"testing"

	"time"

	"github.com/CptPakundo/MPRP/internal/core"

	"github.com/CptPakundo/MPRP/internal/engine"
)

// eventDeadline is how long a test of a player's events waits for each step. The regular check is a minute away
// (PollInterval 60000), so a pause that shows within this was brought by the event, however slow the machine is: a
// tighter wait would test the machine's speed (a loaded machine can stall a step for seconds), and a watch whose first
// connection fails tries again only after watchRetry (5 s). The wait is the test's own: nothing says when the
// engine has seen the event, so it cannot wait on the event instead.
const eventDeadline = 30 * time.Second

// setupStall is how long an event test's setup may stand still before the engine is asked to check again (settled).
const setupStall = time.Second

// settled waits for a step of an event test's setup (Discord connected, the player watched, a status shown). The
// regular check is a minute away, so one check that misses (a player's first answer late on a loaded machine, a first
// login to Discord that fails) would hold the setup up past eventDeadline: once the setup has stood still for
// setupStall, the engine is asked to check again. A setup that goes through at once, the usual case, is never woken;
// the step under test (the pause) never is, since a check brought forward then could show the pause without the event.
func settled(t *testing.T, e *engine.Engine, what string, f func() bool) {
	t.Helper()
	start := time.Now()
	eventuallyWithin(t, eventDeadline, what, func() bool {
		if f() {
			return true
		}
		if time.Since(start) >= setupStall {
			e.Wake()
		}
		return false
	})
}

// showOnFailure shows the engine's status, its log and how many connections watch the fake player when the test
// fails: they tell a check that missed from a watch that did not connect, or connected twice.
func showOnFailure(t *testing.T, e *engine.Engine, l *logs, watchers func() int) {
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("status: %+v\nwatchers: %d\nlog:\n%s", e.Status(), watchers(), strings.Join(l.list(), "\n"))
		}
	})
}

// With mpv's events, a pause shows at once although the next regular check is a minute away.
func TestMpvPauseShowsAtOnce(t *testing.T) {
	t.Parallel()
	m := newFakeMpv(t, map[string]any{
		"path": "/v/Sample Movie (2001).mkv", "filename": "Sample Movie (2001).mkv",
		"pause": false, "time-pos": 60.0, "duration": 1500.0, "speed": 1.0, "idle-active": false,
	})
	e, d, l := newTestEngine(t, withPort(deadPort(t)), withPipes([]engine.PlayerPipe{{ID: core.Mpv, Path: m.path, Events: true}}), func(cfg *core.Config, _ *engine.Options) {
		cfg.PollInterval = 60000
	})
	showOnFailure(t, e, l, m.watchers)
	e.Start()
	// the first check finds mpv and connects to Discord; the next regular one would be a minute later
	settled(t, e, "connected and watching", func() bool { return e.Status().Discord == "connected" && m.watchers() == 1 })
	// the playing status goes out on its own: it must be sent before the pause, or it is taken for the pause's
	settled(t, e, "playing shown", func() bool { return len(d.list()) > 0 && !isClear(d) && e.Status().NowPlaying != nil })
	n := len(d.list())

	m.set("pause", true)
	m.event(`{"event":"property-change","id":1,"name":"pause","data":true}`)
	eventuallyWithin(t, eventDeadline, "the pause sent", func() bool {
		return len(d.list()) > n && e.Status().Paused && strings.Contains(lastDetails(d), "1:00 / 25:00")
	})
}
