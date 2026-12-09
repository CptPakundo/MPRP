package engine_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/engine"
)

// The Never show list also matches where a server keeps the item: a Plex library's name, or a folder of the file's
// path on the Plex, Jellyfin or Emby server. Nothing is shown then, and the path never reaches the log.
func TestNeverShowMatchesServerLibraryAndPath(t *testing.T) {
	t.Parallel()
	hide := func(entries ...string) testMod {
		return func(cfg *core.Config, _ *engine.Options) { cfg.HideFiles = entries }
	}
	for _, c := range []struct {
		name  string
		start func(t *testing.T) (*engine.Engine, *disc, *logs, func())
	}{
		{"Plex library", func(t *testing.T) (*engine.Engine, *disc, *logs, func()) {
			p := newFakePlex(t)
			e, d, l := newTestEngine(t, withPort(deadPort(t)), shortPause, withPlex(p), hide("TV"))
			return e, d, l, func() { p.play(60000, "playing") }
		}},
		{"Plex folder", func(t *testing.T) (*engine.Engine, *disc, *logs, func()) {
			p := newFakePlex(t)
			e, d, l := newTestEngine(t, withPort(deadPort(t)), shortPause, withPlex(p), hide("/data/shows/*"))
			return e, d, l, func() { p.play(60000, "playing") }
		}},
		{"Jellyfin folder", func(t *testing.T) (*engine.Engine, *disc, *logs, func()) {
			f := newFakeJellyfin(t)
			e, d, l := newTestEngine(t, withPort(deadPort(t)), shortPause, withJellyfin(f, "Jellyfin"), hide("Kids"))
			return e, d, l, func() {}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			inBubble(t, func(t *testing.T) {
				e, d, l, play := c.start(t)
				e.Start()
				play()
				eventually(t, "hidden", func() bool { return e.Status().Hidden })
				for _, a := range d.list() {
					if act, _ := a["activity"].(map[string]any); act != nil && strings.Contains(fmt.Sprint(act["name"], act["details"]), "Sample") {
						t.Fatalf("a hidden item reached Discord: %v", act)
					}
				}
				for _, line := range l.l {
					if strings.Contains(line, "/data/") || strings.Contains(line, "/media/") {
						t.Fatalf("a server path reached the log: %s", line)
					}
				}
			})
		})
	}

	// without a matching entry the same item shows as usual
	inBubble(t, func(t *testing.T) {
		p := newFakePlex(t)
		e, d, _ := newTestEngine(t, withPort(deadPort(t)), shortPause, withPlex(p), hide("Movies"))
		e.Start()
		p.play(60000, "playing")
		eventually(t, "shown", func() bool { return len(d.list()) > 0 && !isClear(d) })
		if e.Status().Hidden {
			t.Fatal("hidden although no entry matches")
		}
	})
}

// "Why this title?" names the file and what was read from it while it shows, never the folder path, and is gone
// once nothing plays.
func TestStatusExplainsTheTitle(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d, _ := setup(t)
		e.Start()
		eventually(t, "shown", func() bool { return len(d.list()) >= 1 && len(e.Status().Why) > 0 })
		why := strings.Join(e.Status().Why, "\n")
		for _, want := range []string{`MPC-HC: "Show.Name.S01E01.720p.mkv"`, `Read as: title "Show Name"`, "season 1", "episode 1"} {
			if !strings.Contains(why, want) {
				t.Errorf("Why is missing %q:\n%s", want, why)
			}
		}

		m.set(func(m *mpc) { m.file, m.filepath = "E03.mkv", `C:\TV\Sample Show\Season 1\E03.mkv` })
		eventually(t, "the next file", func() bool { return strings.Contains(strings.Join(e.Status().Why, "\n"), `"E03.mkv"`) })
		why = strings.Join(e.Status().Why, "\n")
		if !strings.Contains(why, "show name from its folder") || strings.Contains(why, `C:\`) || strings.Contains(why, `TV\`) {
			t.Fatalf("Why should say the name came from the folder, without the path:\n%s", why)
		}

		m.set(func(m *mpc) { m.state = 0 })
		eventually(t, "nothing playing", func() bool { return e.Status().NowPlaying == nil })
		if w := e.Status().Why; len(w) != 0 {
			t.Fatalf("Why after playback stopped: %q", w)
		}
	})
}

// A hidden title explains nothing: no file name, no title.
func TestHideTitleExplainsNothing(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, _, d, _, _ := privacySetup(t, func(c *core.Config) { c.HideTitle = true })
		e.Start()
		eventually(t, "a status is sent", func() bool { return len(d.list()) >= 1 })
		if w := e.Status().Why; len(w) != 0 {
			t.Fatalf("Why with hideTitle: %q", w)
		}
	})
}
