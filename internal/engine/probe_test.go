package engine_test

import (
	"context"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/core"

	"github.com/CptPakundo/MPRP/internal/engine"
)

func probeNamed(ps []engine.PlayerProbe, part string) *engine.PlayerProbe {
	for i := range ps {
		if strings.Contains(ps[i].Name, part) {
			return &ps[i]
		}
	}
	return nil
}

// The probe says whether a player answers and what it does, and leaves the engine as it was: no status, no log line.
func TestProbeAsksOnceAndChangesNothing(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		m := newMPC(t)
		e, _, l := newTestEngine(t, withPort(m.port))
		before, logged := e.Status(), len(l.list())

		ps := e.Probe(context.Background())
		p := probeNamed(ps, "MPC-")
		if p == nil || !p.Answers || p.State != engine.ProbePlaying {
			t.Fatalf("the web interface plays: %+v", ps)
		}
		m.set(func(m *mpc) { m.state = 1 })
		if p := probeNamed(e.Probe(context.Background()), "MPC-"); p == nil || !p.Answers || p.State != engine.ProbePaused {
			t.Fatalf("paused: %+v", p)
		}
		m.set(func(m *mpc) { m.down = true })
		if p := probeNamed(e.Probe(context.Background()), "MPC-"); p == nil || p.Answers || p.State != "" {
			t.Fatalf("down: %+v", p)
		}

		if after := e.Status(); !reflect.DeepEqual(before, after) {
			t.Errorf("the status changed:\n%+v\n%+v", before, after)
		}
		if n := len(l.list()); n != logged {
			t.Errorf("the probe wrote log lines: %v", l.list()[logged:])
		}
		if e.Status().Running {
			t.Error("the probe started the engine")
		}
	})
}

// Accounts are read from the settings only.
func TestProbeReportsAccountsWithoutAsking(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		e, _, _ := newTestEngine(t, func(cfg *core.Config, _ *engine.Options) { cfg.PlexToken = "x" })
		ps := e.Probe(context.Background())
		if p := probeNamed(ps, "Plex"); p == nil || !p.Account || !p.Answers {
			t.Errorf("Plex: %+v", p)
		}
		if p := probeNamed(ps, "Stremio"); p == nil || !p.Account || p.Answers {
			t.Errorf("Stremio: %+v", p)
		}
	})
}

// allReaders switches on every kind of player that a setting or an option can switch on, without contacting
// anything outside this computer: MPRIS is off so the list is the same on every system.
func allReaders(port int) testMod {
	return func(c *core.Config, o *engine.Options) {
		c.Port, c.Mpris = port, false
		c.VlcPassword, c.KodiPassword = "vlc-password", "kodi-password"
		o.Pipes = func(core.Config) []engine.PlayerPipe {
			return []engine.PlayerPipe{{ID: core.MPCQT, Path: "qt"}, {ID: core.Mpv, Path: "mpv", Events: true}}
		}
		o.PotPlayer = noPotPlayer
	}
}

// Run a check lists the players in the order the engine asks them, the accounts last.
func TestProbeRowsFollowTheAskOrder(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		port := deadPort(t)
		e, _, _ := newTestEngine(t, allReaders(port), func(c *core.Config, _ *engine.Options) {
			c.PlexToken, c.StremioKey, c.JellyfinToken = "plex-token", "stremio-key", "jellyfin-token"
		})
		var got []string
		for _, p := range e.Probe(context.Background()) {
			got = append(got, p.Name)
		}
		want := []string{fmt.Sprintf("MPC-HC, MPC-BE or MPC-QT (web interface, port %d)", port), "MPC-QT", "mpv", "VLC",
			"PotPlayer", "Kodi", "Plex", "Stremio", "Jellyfin or Emby"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("rows %q\nwant %q", got, want)
		}
	})
}

// The log line at the start names the places in the order they are asked.
func TestLogNamesThePlacesInTheAskOrder(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		port := deadPort(t)
		e, _, l := newTestEngine(t, allReaders(port))
		e.Start()
		eventually(t, "the start's log line", func() bool { return l.has("Looking for a player on") })
		var line string
		for _, s := range l.list() {
			if strings.Contains(s, "Looking for a player on") {
				line = s
			}
		}
		if runtime.GOOS == "windows" {
			want := fmt.Sprintf("Looking for a player on the web interface on port %d (MPC-HC, MPC-BE, MPC-QT), MPC-QT's own connection, mpv's (mpvsocket), VLC's web interface on port 8080, PotPlayer and Kodi's web server.", port)
			if !strings.HasSuffix(line, want) {
				t.Errorf("log line %q\nwant it to end %q", line, want)
			}
		}
		at := -1
		for _, part := range []string{"the web interface on port", "MPC-QT's own connection", "mpv's", "VLC's web interface", "Kodi's web server"} {
			i := strings.Index(line, part)
			if i <= at {
				t.Fatalf("%q missing or out of order in %q", part, line)
			}
			at = i
		}
	})
}
