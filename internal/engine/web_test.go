package engine_test

import (
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"

	"github.com/CptPakundo/MPRP/internal/engine"

	"github.com/CptPakundo/MPRP/internal/pipe/pipetest"
)

// The players that are asked over the network with settings the user can get wrong (VLC's web interface, Kodi's web
// server) keep a problem that needs the user: logged once, shown in the window as the hint. These tests pin when that
// problem ends and what it looks like, whichever way the engine keeps it.

// The long texts of a refused password and of another program at the address (the hint in the window and the log line).
const (
	vlcRefusedLong = "VLC refused the password. It has to match the one in VLC (Preferences > All > Interface > Main interfaces > Lua); Set up the player connection fills it in."
	vlcNotVLCFmt   = "Port %d answers, but not as VLC. Another program may be using it (Players > VLC web interface port)."
	kodiRefused    = "Kodi refused the user name or password. They have to match the ones in Kodi (Settings > Services > Control)."
	kodiNotKodi    = "The Kodi address answers, but not as Kodi. Check the address and port (Players > Kodi web server address)."
)

// The short texts of Run a check.
const (
	vlcRefusedShort  = "VLC refused the password."
	kodiRefusedShort = "Kodi refused the user name or password."
)

// webLookWait is how long a test lets the engine ask again (a few checks) before it says the problem stays away.
const webLookWait = 700 * time.Millisecond

// webKind is one web player as a test sees it: how to point the settings at a fake that refuses the password, at a
// program that is not that player, and how to switch the player off.
type webKind struct {
	name     string
	refused  string                                            // the long text of a refused password
	refuse   func(t *testing.T) func(c *core.Config)           // a fake with another password than the one set
	notThere func(t *testing.T) (func(c *core.Config), string) // another program at the address, and the long text it gives
	off      func(c *core.Config)
}

func (k webKind) mod(t *testing.T) testMod {
	set := k.refuse(t)
	return func(c *core.Config, _ *engine.Options) { set(c) }
}

// notPlayer is a web server that is none of the players.
func notPlayer(t *testing.T) *portServer {
	srv := newMemServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hello") }))
	t.Cleanup(srv.Close)
	return &portServer{url: srv.URL, port: srv.Listener.Addr().(*net.TCPAddr).Port}
}

type portServer struct {
	url  string
	port int
}

var webKinds = []webKind{
	{
		name:    "VLC",
		refused: vlcRefusedLong,
		refuse: func(t *testing.T) func(c *core.Config) {
			v := newFakeVLCWeb(t, "right")
			return func(c *core.Config) { c.VlcPort, c.VlcPassword = v.port, "wrong" }
		},
		notThere: func(t *testing.T) (func(c *core.Config), string) {
			s := notPlayer(t)
			return func(c *core.Config) { c.VlcPort, c.VlcPassword = s.port, "wrong" }, fmt.Sprintf(vlcNotVLCFmt, s.port)
		},
		off: func(c *core.Config) { c.VlcPassword = "" },
	},
	{
		name:    "Kodi",
		refused: kodiRefused,
		refuse: func(t *testing.T) func(c *core.Config) {
			k := newFakeKodi(t)
			return func(c *core.Config) { c.KodiAddress, c.KodiPassword = k.URL, "wrong" }
		},
		notThere: func(t *testing.T) (func(c *core.Config), string) {
			s := notPlayer(t)
			return func(c *core.Config) { c.KodiAddress, c.KodiPassword = s.url, "wrong" }, kodiNotKodi
		},
		off: func(c *core.Config) { c.KodiPassword = "" },
	},
}

// A bubble's fake clock stands still while the test runs, and a check under way finishes before the test goes on
// (synctest.Wait), so no answer to the old settings can come in after a change and bring the problem back.

// Switching the player off (its password emptied) ends its problem at once: it is no longer asked, so only the
// change itself can empty the hint.
func TestWebProblemClearsWhenThePlayerIsSwitchedOff(t *testing.T) {
	for _, k := range webKinds {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			inBubble(t, func(t *testing.T) {
				e, _, _ := newTestEngine(t, withPort(deadPort(t)), k.mod(t))
				e.Start()
				eventually(t, "the hint", func() bool { return e.Status().Hint == k.refused })
				synctest.Wait()
				cfg := e.Config()
				k.off(&cfg)
				e.ApplySettings(cfg)
				if h := e.Status().Hint; h != "" {
					t.Fatalf("the hint stays after the player is switched off: %q", h)
				}
				time.Sleep(webLookWait)
				if h := e.Status().Hint; h != "" {
					t.Errorf("the hint came back: %q", h)
				}
			})
		})
	}
}

// A new run starts without the problem of the last one.
func TestWebProblemClearsOnANewRun(t *testing.T) {
	for _, k := range webKinds {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			inBubble(t, func(t *testing.T) {
				e, _, _ := newTestEngine(t, withPort(deadPort(t)), k.mod(t))
				e.Start()
				eventually(t, "the hint", func() bool { return e.Status().Hint == k.refused })
				e.Stop()
				e.EditConfig(k.off)
				e.Start()
				if h := e.Status().Hint; h != "" {
					t.Fatalf("a new run starts with the old hint: %q", h)
				}
				time.Sleep(webLookWait)
				if h := e.Status().Hint; h != "" {
					t.Errorf("the hint came back: %q", h)
				}
			})
		})
	}
}

// Resting forgets the problem (nothing is asked meanwhile); the hint returns when the engine looks again.
func TestWebProblemClearsWhileResting(t *testing.T) {
	for _, k := range webKinds {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			// not in a bubble: the engine looks for Discord's endpoint with pipe.Exists (see inBubble)
			var mayRest atomic.Bool
			set := k.refuse(t)
			cfg := core.DefaultConfig()
			cfg.Port, cfg.PollInterval, cfg.ShowArtwork = deadPort(t), 250, false
			set(&cfg)
			e := engine.New(cfg, engine.Options{HTTPClient: memClient, Pipes: noPipes, MPRIS: noMPRIS, PotPlayer: noPotPlayer, KodiEvents: noKodiEvents,
				DiscordPaths: []string{pipetest.Path(t)}, CacheFile: filepath.Join(t.TempDir(), "c.json"), MayRest: mayRest.Load})
			t.Cleanup(e.Stop)
			e.Start()
			eventually(t, "the hint", func() bool { return e.Status().Hint == k.refused })

			mayRest.Store(true)
			eventually(t, "resting without the hint", func() bool { s := e.Status(); return s.Resting && s.Hint == "" })
			time.Sleep(time.Second) // four checks: a resting engine asks nothing
			if s := e.Status(); !s.Resting || s.Hint != "" {
				t.Fatalf("while resting: %+v", s)
			}

			mayRest.Store(false)
			e.Wake()
			eventually(t, "the hint returns", func() bool { s := e.Status(); return !s.Resting && s.Hint == k.refused })
		})
	}
}

// Both web players in trouble: the window shows VLC's text, a space, Kodi's text (the order they are asked in).
func TestHintsInTheAskOrder(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		mods := []testMod{withPort(deadPort(t))}
		for _, k := range webKinds {
			mods = append(mods, k.mod(t))
		}
		e, _, _ := newTestEngine(t, mods...)
		e.Start()
		want := vlcRefusedLong + " " + kodiRefused
		eventually(t, "both hints", func() bool {
			return strings.Contains(e.Status().Hint, "Kodi refused") && strings.Contains(e.Status().Hint, "VLC refused")
		})
		if h := e.Status().Hint; h != want {
			t.Errorf("hint %q\nwant %q", h, want)
		}
	})
}

// The long text is logged once while it lasts, and again when a different problem came and this one returns.
func TestWebProblemLoggedOnce(t *testing.T) {
	for _, k := range webKinds {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			inBubble(t, func(t *testing.T) {
				e, _, l := newTestEngine(t, withPort(deadPort(t)))
				refuse := k.refuse(t)
				e.EditConfig(refuse)
				e.Start()
				eventually(t, "the hint", func() bool { return e.Status().Hint == k.refused })
				time.Sleep(webLookWait) // several checks
				if n := countLogs(l, k.refused); n != 1 {
					t.Fatalf("logged %d times over several checks, want once", n)
				}

				other, otherText := k.notThere(t)
				e.EditConfig(other) // no reaction of its own: the next check meets the other problem
				eventually(t, "the other problem", func() bool { return e.Status().Hint == otherText })
				time.Sleep(webLookWait)
				if n := countLogs(l, otherText); n != 1 {
					t.Errorf("the other problem was logged %d times, want once", n)
				}

				e.EditConfig(refuse)
				eventually(t, "the first problem again", func() bool { return e.Status().Hint == k.refused })
				time.Sleep(webLookWait)
				if n := countLogs(l, k.refused); n != 2 {
					t.Errorf("the first problem was logged %d times, want twice (it changed in between)", n)
				}
			})
		})
	}
}

// Run a check names the problem in its short text, and changes nothing in the engine (which is not running).
func TestProbeShowsWebProblems(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		mods := []testMod{withPort(deadPort(t))}
		for _, k := range webKinds {
			mods = append(mods, k.mod(t))
		}
		e, _, l := newTestEngine(t, mods...)
		logged := len(l.list())
		ps := e.Probe(t.Context())
		for name, want := range map[string]string{"VLC": vlcRefusedShort, "Kodi": kodiRefusedShort} {
			p := probeNamed(ps, name)
			if p == nil || p.Answers || p.Problem != want {
				t.Errorf("%s: %+v, want the problem %q", name, p, want)
			}
		}
		if h := e.Status().Hint; h != "" {
			t.Errorf("the probe set the engine's hint: %q", h)
		}
		if n := len(l.list()); n != logged {
			t.Errorf("the probe wrote log lines: %v", l.list()[logged:])
		}
	})
}
