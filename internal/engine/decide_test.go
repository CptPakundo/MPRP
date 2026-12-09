package engine

import (
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// TestDecide lists the paths of one check through decide, the check's logic without I/O, clock or lock: for each, the
// step, the whole state after it (want: the input with only the named changes), the flags and the exact lines.
func TestDecide(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	const file, hour = "Sample Show S01E02.mkv", 3_600_000
	info := func(player string, state, pos int) *core.Info {
		return &core.Info{Player: player, File: file, State: state, Position: pos, Duration: hour}
	}
	playing := func(pos int) *core.Info { return info("MPC-HC", core.StatePlaying, pos) }
	paused := func(pos int) *core.Info { return info("MPC-HC", core.StatePaused, pos) }
	prevOf := func(i *core.Info, at time.Time) *core.Prev {
		_, p := core.NeedsUpdate(nil, i, at.UnixMilli())
		return p
	}
	see := func(i *core.Info, at time.Time, cfg core.Config) observation {
		return observation{info: i, at: at, cfg: cfg, active: true}
	}
	// up: a status shown for MPC-HC playing at one minute, at t0; held: the same video paused there since t0.
	up := checkState{player: "MPC-HC", prev: prevOf(playing(60_000), t0)}
	held := checkState{player: "MPC-HC", prev: prevOf(paused(60_000), t0), pause: pauseState{paused: true, since: t0}}
	with := func(s checkState, change func(*checkState)) checkState {
		change(&s)
		return s
	}
	shown := world{shown: true, ready: true, pauseUnit: time.Minute}
	ten := t0.Add(10 * time.Second)
	pauseFive := core.Config{PauseClearMinutes: 5}
	const (
		noPlayer = "No player reachable (closed, or its web interface or IPC is off)."
		began    = "Discord's screen share began: the status is sent as Playing, so Discord names the stream after the title."
		ended    = "Discord's screen share ended: the usual status is back."
	)

	cases := []struct {
		name         string
		s            checkState
		w            world
		o            observation
		step         step
		change       func(*checkState) // nil: next is s unchanged
		showLive     bool
		pauseCleared bool
		visible      bool // activeVisible
		log          []string
	}{
		{name: "the first silent check while shown asks again", s: up, w: shown, o: observation{at: ten},
			step: stepAskAgain, change: func(n *checkState) { n.missed = true }},
		{name: "the second silent check clears", s: with(up, func(s *checkState) { s.missed = true }), w: shown, o: observation{at: ten},
			step: stepClearIdle, change: func(n *checkState) { n.missed, n.player = false, "" }, log: []string{noPlayer}},
		{name: "silent while nothing is shown clears at once", s: checkState{player: "MPC-HC"}, w: world{ready: true}, o: observation{at: ten},
			step: stepClearIdle, change: func(n *checkState) { n.player = "" }, log: []string{noPlayer}},
		{name: "silent with no player before: no line", s: checkState{}, w: world{}, o: observation{at: ten}, step: stepClearIdle},
		{name: "another player answers while Discord is not connected", s: up, w: world{shown: true}, o: see(info("mpv", core.StatePlaying, 0), ten, core.Config{}),
			step: stepConnect, change: func(n *checkState) { n.player = "mpv" }, visible: true, log: []string{"mpv detected."}},
		{name: "ended: idle", s: up, w: shown, o: observation{info: paused(hour - 1000), at: ten, ended: true},
			step: stepClearIdle},
		{name: "hidden: idle", s: up, w: shown, o: observation{info: playing(70_000), at: ten, active: true, hidden: true},
			step: stepClearIdle},
		{name: "active and not connected: connect, nothing booked (no prev, no live, no resend)",
			s: with(up, func(s *checkState) { s.resend, s.missed = true, true }), w: world{shown: true, retryAt: t0.Add(time.Hour)},
			o:    observation{info: playing(500_000), at: ten, active: true, live: true},
			step: stepConnect, change: func(n *checkState) { n.missed = false }, visible: true},
		{name: "a stream begins", s: up, w: shown, o: observation{info: playing(70_000), at: ten, active: true, live: true},
			step: stepSend, change: func(n *checkState) { n.live = true }, showLive: true, visible: true, log: []string{began}},
		{name: "a stream ends", s: with(up, func(s *checkState) { s.live = true }), w: shown, o: see(playing(70_000), ten, core.Config{}),
			step: stepSend, change: func(n *checkState) { n.live = false }, showLive: true, visible: true, log: []string{ended}},
		{name: "a change by the player sends", s: up, w: shown, o: see(playing(500_000), ten, core.Config{}),
			step: stepSend, change: func(n *checkState) { n.prev = prevOf(playing(500_000), ten) }, visible: true},
		{name: "unchanged: nothing", s: with(up, func(s *checkState) { s.missed = true }), w: shown, o: see(playing(70_000), ten, core.Config{}),
			step: stepNothing, change: func(n *checkState) { n.missed = false }, visible: true},
		{name: "resend sends and is consumed", s: with(up, func(s *checkState) { s.resend = true }), w: shown, o: see(playing(70_000), ten, core.Config{}),
			step: stepSend, change: func(n *checkState) { n.resend = false }, visible: true},
		{name: "a recheck due while playing the same file sends", s: with(up, func(s *checkState) {
			s.recheck = recheckState{key: "MPC-HC/" + file, at: t0.Add(5 * time.Second), n: 1}
		}),
			w: shown, o: see(playing(70_000), ten, core.Config{}),
			step: stepSend, change: func(n *checkState) { n.recheck.at = time.Time{} }, visible: true},
		{name: "a recheck not due yet: nothing", s: with(up, func(s *checkState) { s.recheck = recheckState{key: "MPC-HC/" + file, at: t0.Add(time.Minute), n: 1} }),
			w: shown, o: see(playing(70_000), ten, core.Config{}), step: stepNothing, visible: true},
		{name: "a recheck due while paused: nothing", s: with(held, func(s *checkState) {
			s.recheck = recheckState{key: "MPC-HC/" + file, at: t0.Add(5 * time.Second), n: 1}
		}),
			w: shown, o: see(paused(60_000), ten, core.Config{}), step: stepNothing, visible: true},
		{name: "cleared after a pause, unchanged within a longer limit: nothing", s: with(held, func(s *checkState) { s.pause.cleared = true }),
			w: world{ready: true, pauseUnit: time.Minute}, o: see(paused(60_000), t0.Add(10*time.Minute), core.Config{PauseClearMinutes: 30}),
			step: stepNothing, visible: true},
		{name: "cleared after a pause, still past the limit: marked again, Discord not asked", s: with(held, func(s *checkState) { s.pause.cleared = true }),
			w: world{ready: true, pauseUnit: time.Minute}, o: see(paused(60_000), t0.Add(10*time.Minute), pauseFive),
			step: stepNothing, pauseCleared: true, visible: true},
		{name: "cleared after a pause, the setting turned off: sends", s: with(held, func(s *checkState) { s.pause.cleared = true }),
			w: world{ready: true, pauseUnit: time.Minute}, o: see(paused(60_000), t0.Add(10*time.Minute), core.Config{}),
			step: stepSend, change: func(n *checkState) { n.pause.cleared = false }, visible: true},
		{name: "cleared after a pause, resumed: sends", s: with(held, func(s *checkState) { s.pause.cleared = true }),
			w: world{ready: true, pauseUnit: time.Minute}, o: see(playing(60_000), t0.Add(10*time.Minute), pauseFive),
			step: stepSend, change: func(n *checkState) {
				n.prev, n.pause = prevOf(playing(60_000), t0.Add(10*time.Minute)), pauseState{}
			}, visible: true},
		{name: "paused past the limit with a status up: clear it", s: held, w: shown, o: see(paused(60_000), t0.Add(6*time.Minute), pauseFive),
			step: stepClearPaused, visible: true},
		{name: "paused past the limit with none up: mark it cleared", s: held, w: world{ready: true, pauseUnit: time.Minute},
			o:    see(paused(60_000), t0.Add(6*time.Minute), pauseFive),
			step: stepNothing, change: func(n *checkState) { n.pause.cleared = true }, pauseCleared: true, visible: true},
		{name: "paused within the limit: nothing", s: held, w: shown, o: see(paused(60_000), t0.Add(4*time.Minute), pauseFive),
			step: stepNothing, visible: true},
		{name: "pausing starts the clock", s: up, w: shown, o: see(paused(70_000), ten, pauseFive),
			step: stepSend, change: func(n *checkState) {
				n.prev, n.pause = prevOf(paused(70_000), ten), pauseState{paused: true, since: ten}
			}, visible: true},
		{name: "a seek while paused restarts the clock", s: held, w: shown, o: see(paused(500_000), t0.Add(6*time.Minute), pauseFive),
			step: stepSend, change: func(n *checkState) {
				n.prev, n.pause.since = prevOf(paused(500_000), t0.Add(6*time.Minute)), t0.Add(6*time.Minute)
			}, visible: true},
		{name: "due within the backoff: nothing, and it stays due", s: up, w: world{shown: true, ready: true, retryAt: t0.Add(time.Hour)},
			o:    see(playing(500_000), ten, core.Config{}),
			step: stepNothing, change: func(n *checkState) { n.prev, n.resend = prevOf(playing(500_000), ten), true }, visible: true},
		{name: "due after the backoff: sends", s: with(up, func(s *checkState) { s.resend = true }), w: world{shown: true, ready: true, retryAt: t0},
			o: see(playing(70_000), ten, core.Config{}), step: stepSend, change: func(n *checkState) { n.resend = false }, visible: true},
		{name: "the stream bar moved: sends", s: with(up, func(s *checkState) { s.barShown = "an older bar" }), w: shown,
			o: see(playing(70_000), ten, core.Config{StreamTitle: core.StreamAlways}), step: stepSend, visible: true},
		{name: "the stream bar did not move: nothing", s: with(up, func(s *checkState) {
			s.barShown = streamBar(playing(70_000), &core.Config{StreamTitle: core.StreamAlways})
		}), w: shown, o: see(playing(70_000), ten, core.Config{StreamTitle: core.StreamAlways}), step: stepNothing, visible: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var before core.Prev
			if c.s.prev != nil {
				before = *c.s.prev
			}
			d := decide(c.s, c.w, c.o)
			want := c.s
			if c.change != nil {
				c.change(&want)
			}
			if d.step != c.step {
				t.Errorf("step %d, want %d", d.step, c.step)
			}
			if !reflect.DeepEqual(d.next, want) {
				t.Errorf("next\n got %+v (prev %+v)\nwant %+v (prev %+v)", d.next, d.next.prev, want, want.prev)
			}
			if d.showLive != c.showLive || d.pauseCleared != c.pauseCleared || d.activeVisible != c.visible {
				t.Errorf("showLive %v pauseCleared %v activeVisible %v, want %v %v %v", d.showLive, d.pauseCleared, d.activeVisible, c.showLive, c.pauseCleared, c.visible)
			}
			var lines []string
			for _, l := range d.log {
				if l.level != slog.LevelInfo {
					t.Errorf("level %q for %q", l.level, l.msg)
				}
				lines = append(lines, l.msg)
			}
			if !reflect.DeepEqual(lines, c.log) {
				t.Errorf("log %q, want %q", lines, c.log)
			}
			// pure: the input is left as it was, and the same inputs give the same decision
			if c.s.prev != nil && *c.s.prev != before {
				t.Errorf("decide changed the Prev it was given")
			}
			if again := decide(c.s, c.w, c.o); !reflect.DeepEqual(again, d) {
				t.Errorf("a second call decided otherwise: %+v, then %+v", d, again)
			}
		})
	}
}
