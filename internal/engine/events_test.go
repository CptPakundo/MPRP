package engine_test

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/dbus"
	"github.com/CptPakundo/MPRP/internal/dbus/dbustest"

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

// A burst of events (seeking) makes one early check, and early checks are at least nudgeGap apart. The nudger only
// uses timers, so the test runs on synctest's clock: the seconds it waits through take no time.
func TestNudgesArePaced(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		e := engine.NewBareEngine()
		wakes := 0
		count := func(d time.Duration) {
			deadline := time.After(d)
			for {
				select {
				case <-e.WakeSignal():
					wakes++
				case <-deadline:
					return
				}
			}
		}
		for i := 0; i < 20; i++ {
			e.Nudge()
		}
		count(engine.NudgeDelay + 500*time.Millisecond)
		if wakes != 1 {
			t.Fatalf("%d checks after a burst; want 1", wakes)
		}
		e.Nudge() // right after: waits for the gap
		count(time.Second)
		if wakes != 1 {
			t.Fatalf("an early check came within the gap (%d)", wakes)
		}
		count(engine.NudgeGap)
		if wakes != 2 {
			t.Fatalf("%d checks; the waiting one should come after the gap", wakes)
		}
	})
}

// fakeKodiEvents is Kodi's web server (as newFakeKodi, with a speed that can change) and its notification port.
type fakeKodiEvents struct {
	web     *httptest.Server
	ln      net.Listener
	speed   atomic.Int32
	mu      sync.Mutex
	clients []net.Conn
}

func newFakeKodiEvents(t *testing.T) *fakeKodiEvents {
	k := &fakeKodiEvents{}
	k.speed.Store(1)
	k.web = newMemServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		result := map[string]string{
			"Player.GetActivePlayers": `[{"playerid":1,"playertype":"internal","type":"video"}]`,
			"Player.GetItem":          `{"item":{"type":"movie","label":"Sample Movie","title":"Sample Movie","year":2020,"file":"/storage/movies/Sample Movie (2020).mkv"}}`,
			"Player.GetProperties":    `{"speed":` + strconv.Itoa(int(k.speed.Load())) + `,"time":{"hours":0,"minutes":10,"seconds":0,"milliseconds":0},"totaltime":{"hours":1,"minutes":30,"seconds":0,"milliseconds":0}}`,
		}[req.Method]
		w.Write([]byte(`{"id":1,"jsonrpc":"2.0","result":` + result + `}`))
	}))
	t.Cleanup(k.web.Close)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	k.ln = ln
	t.Cleanup(func() {
		ln.Close()
		k.mu.Lock()
		for _, c := range k.clients {
			c.Close()
		}
		k.mu.Unlock()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			k.mu.Lock()
			k.clients = append(k.clients, c)
			k.mu.Unlock()
		}
	}()
	return k
}

func (k *fakeKodiEvents) connected() int { k.mu.Lock(); defer k.mu.Unlock(); return len(k.clients) }

func (k *fakeKodiEvents) notify(method string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, c := range k.clients {
		c.Write([]byte(`{"jsonrpc":"2.0","method":"` + method + `","params":{"data":{"player":{"playerid":1}},"sender":"xbmc"}}`))
	}
}

// Kodi's notifications bring the check forward too.
func TestKodiPauseShowsAtOnce(t *testing.T) {
	t.Parallel()
	k := newFakeKodiEvents(t)
	e, d, l := newTestEngine(t, withPort(deadPort(t)), withKodi(k.web.URL, "secret"), func(cfg *core.Config, o *engine.Options) {
		cfg.PollInterval = 60000
		o.KodiEvents = func() string { return k.ln.Addr().String() }
	})
	showOnFailure(t, e, l, k.connected)
	e.Start()
	settled(t, e, "connected and listening", func() bool { return e.Status().Discord == "connected" && k.connected() == 1 })
	n := len(d.list())
	k.speed.Store(0)
	k.notify("Player.OnPause")
	eventuallyWithin(t, eventDeadline, "the pause sent", func() bool { return len(d.list()) > n && e.Status().Paused })
}

// MPRIS players' signals bring the check forward on the systems that read MPRIS; elsewhere the bus is never watched.
func TestMPRISPauseShowsAtOnce(t *testing.T) {
	t.Parallel()
	bus := dbustest.New(t)
	var paused atomic.Bool
	e, d, l := newTestEngine(t, withPort(deadPort(t)), func(cfg *core.Config, o *engine.Options) {
		cfg.PollInterval = 60000
		o.MPRISBus = bus.Address
		o.MPRIS = func(time.Duration) []*core.Info {
			state := 2
			if paused.Load() {
				state = 1
			}
			in := core.NewInfo("Sample Movie (2020).mkv", "/v/Sample Movie (2020).mkv", "/v", state, 60000, 5400000, 1)
			in.Player = "Celluloid"
			return []*core.Info{in}
		}
	})
	e.Start()
	if !engine.HasMPRIS {
		time.Sleep(500 * time.Millisecond)
		if bus.Watchers() != 0 {
			t.Fatalf("the bus is watched on %s", runtime.GOOS)
		}
		return
	}
	showOnFailure(t, e, l, bus.Watchers)
	settled(t, e, "connected and watching", func() bool { return e.Status().Discord == "connected" && bus.Watchers() == 1 })
	n := len(d.list())
	paused.Store(true)
	bus.Emit(&dbus.Message{Serial: 9, Path: "/org/mpris/MediaPlayer2", Interface: "org.freedesktop.DBus.Properties", Member: "PropertiesChanged",
		Sender: ":1.9", Signature: "sa{sv}as", Body: []any{"org.mpris.MediaPlayer2.Player", map[string]any{"PlaybackStatus": dbus.Variant{Sig: "s", Value: "Paused"}}, []any{}}})
	eventuallyWithin(t, eventDeadline, "the pause sent", func() bool { return len(d.list()) > n && e.Status().Paused })
}
