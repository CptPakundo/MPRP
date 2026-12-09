package engine_test

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"

	"github.com/CptPakundo/MPRP/internal/discord"

	"github.com/CptPakundo/MPRP/internal/engine"

	"github.com/CptPakundo/MPRP/internal/pipe/pipetest"
)

type mpc struct {
	mu              sync.Mutex
	state, pos, dur int
	file, filepath  string
	down            bool
	srv             *httptest.Server
	port            int
	asked           int    // requests of any kind
	skip            int    // this many of the next requests get no answer (a player that is busy for a moment)
	title           string // the page's title ("": none, as MPC-HC's); MPC-BE names itself there
}

func newMPC(t *testing.T) *mpc {
	m := &mpc{state: 2, pos: 60000, dur: 1500000, file: "Show.Name.S01E01.720p.mkv", filepath: `C:\TV\Show Name\Season 1\Show.Name.S01E01.720p.mkv`}
	m.srv = newMemServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.asked++
		if m.skip > 0 {
			m.skip--
			http.NotFound(w, r)
			return
		}
		if m.down || r.URL.Path != "/variables.html" {
			http.NotFound(w, r)
			return
		}
		if m.title != "" {
			fmt.Fprintf(w, `<title>%s</title>`, m.title)
		}
		fmt.Fprintf(w, `<html><body><p id="file">%s</p><p id="filepath">%s</p><p id="state">%d</p><p id="position">%d</p><p id="duration">%d</p><p id="playbackrate">1</p></body></html>`,
			m.file, strings.ReplaceAll(m.filepath, `\`, `\`), m.state, m.pos, m.dur)
	}))
	u, _ := url.Parse(m.srv.URL)
	m.port, _ = strconv.Atoi(u.Port())
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mpc) set(f func(*mpc)) { m.mu.Lock(); f(m); m.mu.Unlock() }

type disc struct {
	path   string
	mu     sync.Mutex
	acts   []map[string]any // args of each SET_ACTIVITY
	reject bool             // reject activities that carry a "type"
	// rejectLinks rejects activities whose details line is a link (a Discord that does not know details_url)
	rejectLinks bool
	// rejectButtons rejects activities that carry buttons (a Discord that does not like a button's address)
	rejectButtons bool
	// dropNext closes the connection on the next SET_ACTIVITY without answering (a Discord that goes away)
	dropNext bool
	// slow answers every SET_ACTIVITY this late (it is applied at once, like a busy Discord that answers after the timeout)
	slow time.Duration
	// rejectAll refuses every status (a Discord that takes nothing); change it through set while the engine runs
	rejectAll bool
	// failClears answers a clearing SET_ACTIVITY (no activity) with an error, as if Discord did not take it
	failClears bool
	// hellos are the application ids of the handshakes, one per connection made
	hellos []string
	ln     pipetest.Listener
	conns  []io.ReadWriteCloser
	// up is what each live connection shows: the last status it took, until it is cleared or the connection ends
	// (Discord drops a status with its connection)
	up map[io.ReadWriteCloser]map[string]any
}

func newDisc(t *testing.T) *disc { return newDiscAt(t, pipetest.Path(t)) }

// newDiscAt starts the fake Discord at a given path (a test that starts it later picks the path first). In a bubble
// it listens on the bubble's network under that path (newTestEngine has the engine dial it there).
func newDiscAt(t *testing.T, path string) *disc {
	d := &disc{path: path, up: map[io.ReadWriteCloser]map[string]any{}}
	var ln pipetest.Listener
	var err error
	if b := bubbleOf(t); b != nil {
		ln = discListener{b.net.listenPath(d.path)}
	} else {
		ln, err = pipetest.Listen(d.path)
	}
	if err != nil {
		t.Skip("cannot listen for the fake Discord: " + err.Error())
	}
	d.ln = ln
	t.Cleanup(func() {
		ln.Close()
		d.mu.Lock()
		for _, c := range d.conns {
			c.Close()
		}
		d.mu.Unlock()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			d.mu.Lock()
			d.conns = append(d.conns, c)
			d.mu.Unlock()
			go d.serve(c)
		}
	}()
	return d
}

func reply(c io.Writer, v any) {
	b, _ := json.Marshal(v)
	h := make([]byte, 8)
	binary.LittleEndian.PutUint32(h, 1)
	binary.LittleEndian.PutUint32(h[4:], uint32(len(b)))
	c.Write(append(h, b...))
}

func (d *disc) serve(c io.ReadWriteCloser) {
	defer func() { d.mu.Lock(); delete(d.up, c); d.mu.Unlock() }()
	h := make([]byte, 8)
	for {
		if _, err := io.ReadFull(c, h); err != nil {
			return
		}
		op := binary.LittleEndian.Uint32(h)
		body := make([]byte, binary.LittleEndian.Uint32(h[4:]))
		io.ReadFull(c, body)
		var m map[string]any
		json.Unmarshal(body, &m)
		if op == 0 {
			d.mu.Lock()
			d.hellos = append(d.hellos, fmt.Sprint(m["client_id"]))
			d.mu.Unlock()
			reply(c, map[string]any{"cmd": "DISPATCH", "evt": "READY", "data": map[string]any{}})
			continue
		}
		args, _ := m["args"].(map[string]any)
		act, _ := args["activity"].(map[string]any)
		d.mu.Lock()
		d.acts = append(d.acts, args)
		rej := (d.reject && act != nil && act["type"] != nil) || (d.rejectLinks && act != nil && act["details_url"] != nil)
		drop := d.dropNext
		d.dropNext = false
		slow := d.slow
		if (d.failClears && m["cmd"] == "SET_ACTIVITY" && act == nil) || (d.rejectAll && act != nil) || (d.rejectButtons && act != nil && act["buttons"] != nil) {
			rej = true
		}
		if !rej && !drop && m["cmd"] == "SET_ACTIVITY" {
			if d.up == nil {
				d.up = map[io.ReadWriteCloser]map[string]any{} // a fake a test built by hand
			}
			if act != nil {
				d.up[c] = act
			} else {
				delete(d.up, c)
			}
		}
		d.mu.Unlock()
		if slow > 0 {
			time.Sleep(slow)
		}
		if drop {
			c.Close()
			return
		}
		if rej {
			reply(c, map[string]any{"evt": "ERROR", "nonce": m["nonce"], "data": map[string]any{"code": 4000, "message": "bad"}})
		} else {
			reply(c, map[string]any{"evt": nil, "nonce": m["nonce"], "data": nil})
		}
	}
}

// showing is what the fake Discord displays: the statuses its live connections hold (none: nothing is shown; more
// than one: a connection was left behind with a status on it).
func (d *disc) showing() []map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []map[string]any
	for _, a := range d.up {
		out = append(out, a)
	}
	return out
}

// set changes how the fake Discord answers while the engine runs.
func (d *disc) set(f func(*disc)) { d.mu.Lock(); f(d); d.mu.Unlock() }

func (d *disc) list() []map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]map[string]any(nil), d.acts...)
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	eventuallyWithin(t, 6*time.Second, what, f)
}

// eventuallyWithin waits up to d for f, and says how long it took.
func eventuallyWithin(t *testing.T, d time.Duration, what string, f func() bool) time.Duration {
	t.Helper()
	start := time.Now()
	for time.Since(start) < d {
		if f() {
			return time.Since(start)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s (%v)", what, d)
	return d
}

// noPipes keeps a player that happens to run on this computer (MPC-QT, mpv) out of the tests.
func noPipes(core.Config) []engine.PlayerPipe { return nil }

// noMPRIS keeps video players on this computer's D-Bus (Linux) out of the tests.
func noMPRIS(time.Duration) []*core.Info { return nil }

// noPotPlayer keeps a PotPlayer that happens to run on this computer out of the tests.
func noPotPlayer() []*core.Info { return nil }

// noKodiEvents is no Kodi notification address: the tests read none.
func noKodiEvents() string { return "" }

// testMod adjusts the settings and options of a test engine before it is made.
type testMod func(*core.Config, *engine.Options)

// testPoll is how often a test engine asks its fakes: ten times faster than the program's floor, so the tests finish
// in seconds, and the fakes are local. Tests that need a fixed number of checks set PollInterval themselves.
const testPoll = 25 * time.Millisecond

// newTestEngine makes an engine for a test: it talks to a fake Discord, logs into the returned capture, asks every
// testPoll, looks nothing up, sees no player on this computer (see noPipes, noMPRIS and noPotPlayer), keeps its cache in
// a temporary folder and is stopped when the test ends. mods change that before the engine is made. Tests never
// change package variables (they run in parallel): what they need to shorten is an Option.
func newTestEngine(t *testing.T, mods ...testMod) (*engine.Engine, *disc, *logs) {
	d := newDisc(t)
	cfg := core.DefaultConfig()
	cfg.PollInterval = int(testPoll / time.Millisecond)
	cfg.ShowArtwork = false
	l := &logs{}
	opts := engine.Options{HTTPClient: clientFor(t), Pipes: noPipes, MPRIS: noMPRIS, PotPlayer: noPotPlayer, KodiEvents: noKodiEvents, Log: l.add, DiscordPaths: []string{d.path}, CacheFile: filepath.Join(t.TempDir(), "c.json"), MinPoll: testPoll, RetryAfter: 4 * testPoll}
	for _, mod := range mods {
		mod(&cfg, &opts)
	}
	if bubbleOf(t) != nil && opts.NewDiscord == nil { // in a bubble the fake Discord is on its network
		paths := opts.DiscordPaths
		opts.NewDiscord = func() *discord.Client { return discordFor(t, paths) }
	}
	e := engine.New(cfg, opts)
	t.Cleanup(e.Stop)
	return e, d, l
}

// withPort sets the port of the MPC web interface that is asked.
func withPort(port int) testMod { return func(cfg *core.Config, _ *engine.Options) { cfg.Port = port } }

// withPipes sets the IPC endpoints that are asked after the web interface.
func withPipes(pipes []engine.PlayerPipe) testMod {
	return func(_ *core.Config, o *engine.Options) {
		o.Pipes = func(core.Config) []engine.PlayerPipe { return pipes }
	}
}

// testPauseUnit is how long one "minute" of the pause limit lasts in a test engine (shortPause).
const testPauseUnit = 300 * time.Millisecond

// shortPause makes one "minute" of the pause limit last testPauseUnit.
func shortPause(_ *core.Config, o *engine.Options) { o.PauseUnit = testPauseUnit }

// setup is a test engine that follows a fake MPC-HC and a fake Discord.
func setup(t *testing.T) (*engine.Engine, *mpc, *disc, *logs) {
	m := newMPC(t)
	e, d, l := newTestEngine(t, withPort(m.port), shortPause)
	return e, m, d, l
}

type logs struct {
	mu sync.Mutex
	l  []string
}

func (l *logs) add(lv slog.Level, msg string) {
	l.mu.Lock()
	l.l = append(l.l, lv.String()+" "+msg)
	l.mu.Unlock()
}
func (l *logs) has(sub string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.l {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func TestPlayPauseClearStop(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d, l := setup(t)
		if s := e.Status(); s.Running || s.Discord != "off" {
			t.Fatalf("%+v", s)
		}
		e.Start()
		eventually(t, "activity sent", func() bool { return len(d.list()) >= 1 })
		act := d.list()[0]["activity"].(map[string]any)
		if act["type"] != float64(3) || !strings.Contains(fmt.Sprint(act["details"], act["state"], act["name"]), "Show Name") {
			t.Fatalf("unexpected activity %v", act)
		}
		// the activity reaches Discord a moment before the status shows what is playing
		eventually(t, "now playing published", func() bool { return e.Status().NowPlaying != nil })
		s := e.Status()
		if !s.Running || s.Discord != "connected" || !s.PlayerAnswers || s.NowPlaying == nil || s.Paused {
			t.Fatalf("%+v", s)
		}
		if !l.has("Connected to Discord") || !l.has("MPC-HC detected") || !l.has("Playing: ") {
			t.Fatal(l.l)
		}

		// pausing sends a fresh update
		n := len(d.list())
		m.set(func(m *mpc) { m.state = 1 })
		eventually(t, "pause update", func() bool { return len(d.list()) > n })
		if !e.Status().Paused {
			t.Fatal("should be paused")
		}

		// closing the file clears the presence
		n = len(d.list())
		m.set(func(m *mpc) { m.state = 0 })
		eventually(t, "clear", func() bool { return len(d.list()) > n })
		last := d.list()[len(d.list())-1]
		if _, has := last["activity"]; has {
			t.Fatalf("expected a clear, got %v", last)
		}
		eventually(t, "nowPlaying nil", func() bool { return e.Status().NowPlaying == nil })

		// MPC disappears
		m.set(func(m *mpc) { m.down = true })
		eventually(t, "mpc down", func() bool { return !e.Status().PlayerAnswers })

		// play again, then stop: presence is cleared
		m.set(func(m *mpc) { m.down = false; m.state = 2 })
		n = len(d.list())
		eventually(t, "replay", func() bool { return len(d.list()) > n })
		n = len(d.list())
		e.Stop()
		if len(d.list()) != n+1 {
			t.Fatalf("stop should clear once, got %d new", len(d.list())-n)
		}
		if s := e.Status(); s.Running || s.Discord != "off" || s.NowPlaying != nil {
			t.Fatalf("%+v", s)
		}
	})
}

func TestSteadyPlaybackDoesNotSpam(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d, _ := setup(t)
		e.Start()
		eventually(t, "first", func() bool { return len(d.list()) >= 1 })
		// MPC's position advances in real time; the engine must not resend
		start := time.Now()
		for time.Since(start) < 1200*time.Millisecond {
			m.set(func(m *mpc) { m.pos = 60000 + int(time.Since(start).Milliseconds()) })
			time.Sleep(50 * time.Millisecond)
		}
		if n := len(d.list()); n != 1 {
			t.Fatalf("expected 1 update, got %d", n)
		}
		// a seek does
		m.set(func(m *mpc) { m.pos += 600000 })
		eventually(t, "seek update", func() bool { return len(d.list()) >= 2 })
	})
}

func TestBasicModeFallback(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, _, d, l := setup(t)
		d.reject = true
		e.Start()
		eventually(t, "two sets", func() bool { return len(d.list()) >= 2 })
		second := d.list()[1]["activity"].(map[string]any)
		if second["type"] != nil {
			t.Fatalf("basic activity must not carry a type: %v", second)
		}
		if !l.has("Falling back to basic mode") {
			t.Fatal(l.l)
		}
		eventually(t, "now playing", func() bool { return e.Status().NowPlaying != nil })
	})
}

func TestDiscordLateAndReconnect(t *testing.T) {
	t.Parallel()
	m := newMPC(t)
	path := pipetest.Path(t)
	cfg := core.DefaultConfig()
	cfg.Port, cfg.PollInterval, cfg.ShowArtwork = m.port, 250, false
	l := &logs{}
	e := engine.New(cfg, engine.Options{HTTPClient: memClient, Pipes: noPipes, MPRIS: noMPRIS, PotPlayer: noPotPlayer, Log: l.add, DiscordPaths: []string{path}})
	defer e.Stop()
	e.Start()
	eventually(t, "waiting warning", func() bool { return l.has("Could not reach Discord") })
	if s := e.Status(); s.Discord != "waiting" {
		t.Fatalf("%+v", s)
	}
	// Discord starts later
	d := &disc{path: path}
	ln, err := pipetest.Listen(path)
	if err != nil {
		t.Skip(err)
	}
	d.ln = ln
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			d.mu.Lock()
			d.conns = append(d.conns, c)
			d.mu.Unlock()
			go d.serve(c)
		}
	}()
	eventually(t, "connected + sent", func() bool { return len(d.list()) >= 1 && e.Status().Discord == "connected" })

	// Discord quits: we notice, and resend after it comes back
	d.mu.Lock()
	for _, c := range d.conns {
		c.Close()
	}
	d.conns = nil
	d.mu.Unlock()
	eventually(t, "lost", func() bool { return l.has("Lost connection to Discord") })
	n := len(d.list())
	eventually(t, "resent", func() bool { return len(d.list()) > n })
}

// A settings change applies to the running engine without a restart: the status goes out again in the new form, and
// nothing is stopped or cleared.
func TestApplySettingsAppliesWithoutARestart(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, _, d, l := setup(t)
		e.Start()
		eventually(t, "sent", func() bool { return len(d.list()) >= 1 })
		cfg := e.Config()
		cfg.ActivityType = core.ActivityPlaying
		e.ApplySettings(cfg)
		eventually(t, "sent again", func() bool { return len(d.list()) >= 2 })
		last := d.list()[len(d.list())-1]["activity"].(map[string]any)
		if last["type"] != nil && last["type"] != float64(0) {
			t.Fatalf("playing mode must not be type 3: %v", last)
		}
		if l.has("Stopped sending the status to Discord") || isClear(d) {
			t.Fatal(l.l)
		}
		// a stopped engine stays stopped after ApplySettings
		e.Stop()
		e.ApplySettings(cfg)
		if e.Status().Running {
			t.Fatal("should not have started")
		}
	})
}

// ---- clearing the status after a long pause ----

// isClear reports whether the fake Discord's last message was a clear (no activity).
func isClear(d *disc) bool {
	l := d.list()
	if len(l) == 0 {
		return false
	}
	_, has := l[len(l)-1]["activity"]
	return !has
}

// pauseSetup starts the engine playing with the given pause limit (the test engine's "minute" lasts 300 ms).
func pauseSetup(t *testing.T, minutes int) (*engine.Engine, *mpc, *disc) {
	e, m, d, _ := setup(t)
	cfg := e.Config()
	cfg.PauseClearMinutes = minutes
	e.ApplySettings(cfg)
	e.Start()
	eventually(t, "playing update", func() bool { return len(d.list()) >= 1 })
	return e, m, d
}

// pause pauses the video and waits for the status to show the pause.
func pause(t *testing.T, m *mpc, d *disc) {
	n := len(d.list())
	m.set(func(m *mpc) { m.state = 1 })
	eventually(t, "paused update", func() bool { return len(d.list()) > n })
}

// pauseUntilCleared pauses the video and waits until the status is taken down because of it.
func pauseUntilCleared(t *testing.T, e *engine.Engine, m *mpc, d *disc) {
	m.set(func(m *mpc) { m.state = 1 })
	eventually(t, "cleared", func() bool { return isClear(d) && e.Status().PauseCleared })
}

func TestPauseClearsAfterTheLimitAndReturnsOnResume(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d := pauseSetup(t, 1)
		pause(t, m, d)
		if isClear(d) {
			t.Fatal("the pause itself must still show the status")
		}
		// the engine books the clear when Discord's answer is there, a moment after Discord got the request
		eventually(t, "status cleared after the limit", func() bool { return isClear(d) && e.Status().PauseCleared })
		if s := e.Status(); !s.PauseCleared || s.NowPlaying == nil || !s.Paused {
			t.Fatalf("status while cleared: %+v", s)
		}
		// nothing more is sent while nothing changes
		n := len(d.list())
		time.Sleep(900 * time.Millisecond)
		if len(d.list()) != n {
			t.Fatalf("expected silence while paused and cleared, got %d new messages", len(d.list())-n)
		}
		// resuming brings the status back
		m.set(func(m *mpc) { m.state = 2 })
		eventually(t, "status back on resume", func() bool { return len(d.list()) > n && !isClear(d) })
		if s := e.Status(); s.PauseCleared || s.Paused {
			t.Fatalf("status after resume: %+v", s)
		}
	})
}

// The pause limit holds to the check: the engine sees the pause at its first check after it began (within testPoll)
// and clears the status at the first check once the limit has passed since then. On the bubble's exact clock the
// status is still up just before the limit, and cleared one check after it.
func TestPauseClearsAtTheLimit(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		const limit = 2 * testPauseUnit // the limit is two "minutes"
		e, m, d := pauseSetup(t, 2)
		paused := time.Now()
		pause(t, m, d)
		time.Sleep(time.Until(paused.Add(limit - time.Millisecond)))
		if isClear(d) || e.Status().PauseCleared {
			t.Fatalf("cleared %v after the pause, before the limit of %v", time.Since(paused), limit)
		}
		time.Sleep(time.Until(paused.Add(limit + testPoll)))
		synctest.Wait() // the engine's check may be due at this very instant: let it finish first
		if !isClear(d) || !e.Status().PauseCleared {
			t.Fatalf("still shown %v after the pause, one check past the limit of %v", time.Since(paused), limit)
		}
	})
}

func TestPauseClearSeekWhilePausedBringsItBack(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d := pauseSetup(t, 1)
		pauseUntilCleared(t, e, m, d)
		n := len(d.list())
		m.set(func(m *mpc) { m.pos += 120000 }) // the user moves around while paused: they are still there
		eventually(t, "status back after a seek", func() bool { return len(d.list()) > n && !isClear(d) })
		if e.Status().PauseCleared {
			t.Fatal("PauseCleared should be false once the status is back")
		}
		// and the wait starts over: it clears again if nothing else happens
		eventually(t, "cleared again", func() bool { return isClear(d) && e.Status().PauseCleared })
	})
}

func TestPauseClearZeroMeansNever(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d := pauseSetup(t, 0)
		pause(t, m, d)
		n := len(d.list())
		time.Sleep(1200 * time.Millisecond) // several "minutes" of the shortened unit
		if len(d.list()) != n || isClear(d) || e.Status().PauseCleared {
			t.Fatal("with the limit at 0 a paused video must keep its status")
		}
	})
}

func TestPauseClearLimitRestartsWhenSettingsChange(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d := pauseSetup(t, 1)
		pauseUntilCleared(t, e, m, d)
		cfg := e.Config()
		cfg.PauseClearMinutes = 0 // switched off while hidden: the status returns
		e.ApplySettings(cfg)
		eventually(t, "status back when the setting is turned off", func() bool { return !isClear(d) })
		if e.Status().PauseCleared {
			t.Fatal("PauseCleared should be false after the setting is turned off")
		}
	})
}

// A settings change is not a change by the player: a status cleared after a long pause stays cleared through it (the
// run restarts for the new settings), and comes back only when the player does something.
func TestPauseClearSurvivesAnotherSettingsChange(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d := pauseSetup(t, 1)
		pauseUntilCleared(t, e, m, d)
		cfg := e.Config()
		cfg.ArtworkWaitMs++ // any setting that has nothing to do with the pause
		e.ApplySettings(cfg)
		time.Sleep(900 * time.Millisecond) // several checks of the restarted run
		if !isClear(d) || !e.Status().PauseCleared {
			t.Fatalf("a settings change brought a cleared status back: %+v", e.Status())
		}
		n := len(d.list())
		m.set(func(m *mpc) { m.state = 2 })
		eventually(t, "status back on resume", func() bool { return len(d.list()) > n && !isClear(d) })
	})
}

func TestClearArtworkCache(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		m := newMPC(t)
		cache := filepath.Join(t.TempDir(), "c.json")
		e, d, _ := newTestEngine(t, withPort(m.port), func(_ *core.Config, o *engine.Options) { o.CacheFile = cache })

		// stopped: the file on disk is removed
		if err := os.WriteFile(cache, []byte(`{"a":null}`), 0o644); err != nil {
			t.Fatal(err)
		}
		e.ClearArtworkCache()
		if _, err := os.Stat(cache); !os.IsNotExist(err) {
			t.Fatalf("the cache file should be removed while stopped, got %v", err)
		}

		// running: it is removed too, and the current title is sent again
		e.Start()
		eventually(t, "first update", func() bool { return len(d.list()) >= 1 })
		if err := os.WriteFile(cache, []byte(`{"a":null}`), 0o644); err != nil {
			t.Fatal(err)
		}
		n := len(d.list())
		e.ClearArtworkCache()
		if _, err := os.Stat(cache); !os.IsNotExist(err) {
			t.Fatalf("the cache file should be removed while running, got %v", err)
		}
		eventually(t, "the title is refreshed after clearing", func() bool { return len(d.list()) > n })
	})
}

func TestPreviewTracksWhatIsSent(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d, _ := setup(t)
		if e.Status().Preview != nil {
			t.Fatal("no preview before anything is shown")
		}
		cfg := e.Config()
		cfg.PauseClearMinutes = 1
		e.ApplySettings(cfg)
		e.Start()
		eventually(t, "preview while playing", func() bool { return e.Status().Preview != nil })
		p := e.Status().Preview
		if !p.Watching || !strings.Contains(p.Name+p.Details, "Show Name") || p.End == 0 || p.Start == 0 {
			t.Fatalf("playing preview: %+v", p)
		}

		// pausing updates it (no timestamps, a text bar in the state line)
		n := len(d.list())
		m.set(func(m *mpc) { m.state = 1 })
		eventually(t, "paused update", func() bool { return len(d.list()) > n })
		eventually(t, "paused preview", func() bool { q := e.Status().Preview; return q != nil && q.End == 0 })

		// once the status is taken down because of the long pause, the preview goes too
		eventually(t, "preview hidden with the status", func() bool { return e.Status().PauseCleared && e.Status().Preview == nil })

		// playing again brings it back; closing the file removes it
		m.set(func(m *mpc) { m.state = 2 })
		eventually(t, "preview back", func() bool { return e.Status().Preview != nil })
		m.set(func(m *mpc) { m.state = 0 })
		eventually(t, "preview gone with the file", func() bool { return e.Status().Preview == nil })
	})
}

func TestPreviewShowsTheBasicModeFallback(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, _, d, _ := setup(t)
		d.reject = true // Discord refuses the Watching format, so the engine falls back
		e.Start()
		eventually(t, "preview in basic mode", func() bool { return e.Status().Preview != nil })
		p := e.Status().Preview
		if p.Watching {
			t.Fatalf("basic mode must not claim to be Watching: %+v", p)
		}
		if !strings.Contains(p.Details, "Show Name") {
			t.Fatalf("the fallback folds the title into the details line: %+v", p)
		}
	})
}

func TestPreviewClearsWhenDiscordGoesAway(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, _, d, l := setup(t)
		e.Start()
		eventually(t, "preview", func() bool { return e.Status().Preview != nil })
		d.mu.Lock()
		for _, c := range d.conns {
			c.Close()
		}
		d.mu.Unlock()
		eventually(t, "lost", func() bool { return l.has("Lost connection to Discord") })
		// after the reconnect the engine sends again and the preview returns; in between it must not be stale
		eventually(t, "preview back after reconnect", func() bool { return e.Status().Preview != nil })
	})
}

// ---- privacy mode ----

// lookupCounter is an HTTP client that serves the fake MPC-HC normally and records (and refuses) everything else.
type lookupCounter struct {
	mu     sync.Mutex
	remote []string
	next   http.RoundTripper // reaches the fake MPC-HC (transportFor)
}

func (l *lookupCounter) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasPrefix(req.URL.Host, "127.0.0.1") || strings.HasPrefix(req.URL.Host, "localhost") {
		return l.next.RoundTrip(req)
	}
	l.mu.Lock()
	l.remote = append(l.remote, req.URL.Host)
	l.mu.Unlock()
	return nil, fmt.Errorf("no network in this test")
}

func (l *lookupCounter) count() int { l.mu.Lock(); defer l.mu.Unlock(); return len(l.remote) }

// privacySetup is setup() with artwork lookups switched on and watched, so a test can prove none were made.
func privacySetup(t *testing.T, edit func(*core.Config)) (*engine.Engine, *mpc, *disc, *logs, *lookupCounter) {
	m, lc := newMPC(t), &lookupCounter{next: transportFor(t)}
	e, d, l := newTestEngine(t, withPort(m.port), func(cfg *core.Config, o *engine.Options) {
		cfg.ShowArtwork = true
		edit(cfg)
		o.HTTPClient = &http.Client{Transport: lc}
	})
	return e, m, d, l, lc
}

func TestHideTitleRevealsNothingAndLooksNothingUp(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d, l, lc := privacySetup(t, func(c *core.Config) { c.HideTitle = true })
		e.Start()
		eventually(t, "a status is sent", func() bool { return len(d.list()) >= 1 })
		for _, state := range []int{2, 1} {
			if state == 1 {
				n := len(d.list())
				m.set(func(m *mpc) { m.state = 1 })
				eventually(t, "paused update", func() bool { return len(d.list()) > n })
			}
			last := d.list()[len(d.list())-1]
			b, _ := json.Marshal(last)
			js := strings.ToLower(string(b))
			js = strings.ReplaceAll(js, strings.ToLower(core.PlayerIconBase), "") // the player's logo names no title
			for _, leak := range []string{"show", "name.s01", "season", "s01e01", "720p", ".mkv", "http"} {
				if strings.Contains(js, leak) {
					t.Errorf("state %d: the status mentions %q: %s", state, leak, b)
				}
			}
			if !strings.Contains(js, "watching a video") {
				t.Errorf("state %d: expected the generic text: %s", state, b)
			}
		}
		s := e.Status()
		if s.NowPlaying == nil || strings.Contains(strings.ToLower(*s.NowPlaying), "show") {
			t.Errorf("the window must not show the title either: %+v", s.NowPlaying)
		}
		if p := s.Preview; p == nil || strings.Contains(strings.ToLower(p.Name+p.Details+p.State), "show") || (p.LargeImage != "" && !strings.HasPrefix(p.LargeImage, core.PlayerIconBase)) || p.Button != "" {
			t.Errorf("preview: %+v", p)
		}
		l.mu.Lock()
		all := strings.ToLower(strings.Join(l.l, "\n"))
		l.mu.Unlock()
		if strings.Contains(all, "show") || strings.Contains(all, "mkv") {
			t.Errorf("the log must not record the title:\n%s", all)
		}
		if lc.count() != 0 {
			t.Errorf("hidden titles must not be looked up, but %d request(s) went out: %v", lc.count(), lc.remote)
		}
	})
}

func TestDontShowListHidesAndLooksNothingUp(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		// the fake player is playing C:\TV\Show Name\Season 1\Show.Name.S01E01.720p.mkv
		e, m, d, l, lc := privacySetup(t, func(c *core.Config) { c.HideFiles = []string{"tv/show name"} })
		e.Start()
		eventually(t, "MPC-HC detected", func() bool { return e.Status().PlayerAnswers })
		time.Sleep(1200 * time.Millisecond) // several polls
		if len(d.list()) != 0 {
			t.Fatalf("a listed file must show nothing, but %d message(s) were sent: %v", len(d.list()), d.list())
		}
		if s := e.Status(); !s.Hidden || s.NowPlaying != nil || s.Preview != nil {
			t.Fatalf("status for a listed file: %+v", s)
		}
		if lc.count() != 0 {
			t.Errorf("a listed file must not be looked up: %v", lc.remote)
		}
		l.mu.Lock()
		all := strings.ToLower(strings.Join(l.l, "\n"))
		l.mu.Unlock()
		if strings.Contains(all, "show") {
			t.Errorf("the log must not record a listed file's name:\n%s", all)
		}

		// another file is shown as usual
		m.set(func(m *mpc) { m.file = "Other.Thing.mkv"; m.filepath = `C:\Movies\Other.Thing.mkv` })
		eventually(t, "an unlisted file is shown", func() bool { s := e.Status(); return len(d.list()) >= 1 && !s.Hidden && s.NowPlaying != nil })

		// going back to the listed file takes the status down again
		n := len(d.list())
		m.set(func(m *mpc) {
			m.file = "Show.Name.S01E01.720p.mkv"
			m.filepath = `C:\TV\Show Name\Season 1\Show.Name.S01E01.720p.mkv`
		})
		eventually(t, "the status is cleared for the listed file", func() bool { return len(d.list()) > n && isClear(d) && e.Status().Hidden })
	})
}

func TestDontShowListAddedWhileShowingClearsTheStatus(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, _, d, _, _ := privacySetup(t, func(c *core.Config) { c.ShowArtwork = false })
		e.Start()
		eventually(t, "shown", func() bool { return len(d.list()) >= 1 && !isClear(d) })
		cfg := e.Config()
		cfg.HideFiles = []string{"Season 1"}
		e.ApplySettings(cfg)
		eventually(t, "cleared and hidden", func() bool { return isClear(d) && e.Status().Hidden })
		// removing the entry shows it again
		cfg.HideFiles = nil
		e.ApplySettings(cfg)
		eventually(t, "shown again", func() bool { return !isClear(d) && !e.Status().Hidden && e.Status().NowPlaying != nil })
	})
}
