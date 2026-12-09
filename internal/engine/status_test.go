package engine_test

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"

	"github.com/CptPakundo/MPRP/internal/engine"
)

// Discord is only contacted once something plays: until then the window must not claim it is missing.
func TestDiscordOnStandbyUntilSomethingPlays(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, _, _ := setup(t)
		m.set(func(m *mpc) { m.state = -1 })
		e.Start()
		time.Sleep(600 * time.Millisecond)
		if s := e.Status(); s.Discord != "standby" {
			t.Fatalf("nothing played yet: %+v", s)
		}
		m.set(func(m *mpc) { m.state = 2 })
		eventually(t, "connected", func() bool { return e.Status().Discord == "connected" })
	})
}

// Saving settings that did not change for the engine (app-only options) sends nothing; a real change sends the status
// again, without a restart.
func TestUnchangedSettingsSendNothing(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, _, d, l := setup(t)
		e.Start()
		eventually(t, "shown", func() bool { return e.Status().NowPlaying != nil })
		n := len(d.list())
		e.ApplySettings(e.Config())
		time.Sleep(300 * time.Millisecond)
		if len(d.list()) != n || e.Status().NowPlaying == nil {
			t.Fatalf("unchanged settings sent %d requests to Discord", len(d.list())-n)
		}
		cfg := e.Config()
		cfg.ProgressWidth++
		e.ApplySettings(cfg)
		eventually(t, "sent again for a real change", func() bool { return len(d.list()) > n })
		if strings.Contains(strings.Join(l.list(), "\n"), "Stopped sending the status to Discord.") {
			t.Fatal("a settings change restarted the engine")
		}
	})
}

func (l *logs) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.l...)
}

func TestPausedFlagClearsWhenPlaybackEnds(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, _, _ := setup(t)
		e.Start()
		m.set(func(m *mpc) { m.state = 1 })
		eventually(t, "paused", func() bool { return e.Status().Paused })
		m.set(func(m *mpc) { m.state = -1 })
		eventually(t, "nothing playing, not paused", func() bool { s := e.Status(); return s.NowPlaying == nil && !s.Paused })
		e.Stop()
		if e.Status().Paused {
			t.Fatal("a stopped engine reports paused")
		}
	})
}

func TestStatsCountWhatIsShownAndStayOnThisComputer(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		e, m, d, _ := setup(t)
		file := filepath.Join(t.TempDir(), "stats.json")
		e.EditOptions(func(o *engine.Options) { o.StatsFile = file })
		e.ReloadStats()
		e.Start()
		eventually(t, "shown", func() bool { return len(d.list()) > 0 && !isClear(d) })
		// A real player's position advances; a fake that stands still reads as a seek after three seconds, which a slow
		// run of this test reached (that was the flake).
		stop, begun := make(chan struct{}), time.Now()
		t.Cleanup(func() { close(stop) })
		go func() {
			for {
				select {
				case <-stop:
					return
				case <-time.After(50 * time.Millisecond):
					m.set(func(m *mpc) { m.pos = 60000 + int(time.Since(begun).Milliseconds()) })
				}
			}
		}()
		eventually(t, "time counted", func() bool { return e.Stats().WatchedMs >= 250 })
		s := e.Stats()
		if s.Videos != 1 || s.Players["MPC-HC"] != 1 || s.Matched != 0 || s.Since != time.Now().Format("2006-01-02") {
			t.Fatalf("after one video: %+v", s)
		}
		// pausing and seeking is the same video
		m.set(func(m *mpc) { m.state = 1 })
		eventually(t, "paused", func() bool { return e.Status().Paused })
		paused := e.Stats().WatchedMs
		m.set(func(m *mpc) { m.state = 2; m.pos = 90000 })
		eventually(t, "playing", func() bool { return !e.Status().Paused })
		if s := e.Stats(); s.Videos != 1 {
			t.Errorf("pause or seek counted again: %+v", s)
		}
		if e.Stats().WatchedMs < paused {
			t.Error("watched time went back")
		}
		// another file is another video
		m.set(func(m *mpc) { m.file = "Sample.Show.S01E02.mkv"; m.filepath = `C:\Videos\Sample.Show.S01E02.mkv` })
		eventually(t, "second video", func() bool { return e.Stats().Videos == 2 })
		// a file on the Never show list is not counted
		cfg := e.Config()
		cfg.HideFiles = []string{"Hidden"}
		e.ApplySettings(cfg)
		m.set(func(m *mpc) { m.file = "Hidden Clip.mkv"; m.filepath = `C:\Videos\Hidden Clip.mkv` })
		eventually(t, "hidden", func() bool { return e.Status().Hidden })
		if s := e.Stats(); s.Videos != 2 {
			t.Errorf("a hidden file was counted: %+v", s)
		}
		e.Stop()
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, leak := range []string{"Sample", "Show", "Hidden", "Videos", ".mkv"} {
			if strings.Contains(string(b), leak) {
				t.Errorf("stats.json holds %q:\n%s", leak, b)
			}
		}
		// a new run picks the counts up again, and Reset starts over
		again := engine.New(e.Config(), engine.Options{StatsFile: file})
		if s := again.Stats(); s.Videos != 2 || s.Players["MPC-HC"] != 2 || s.WatchedMs < paused {
			t.Errorf("reloaded: %+v", s)
		}
		again.ResetStats()
		if s := engine.New(e.Config(), engine.Options{StatsFile: file}).Stats(); s.Videos != 0 || s.WatchedMs != 0 || len(s.Players) != 0 {
			t.Errorf("after reset: %+v", s)
		}
	})
}

// failingCatalogs answers no catalog request (the fake player on this computer is reached as usual).
type failingCatalogs struct {
	mu   sync.Mutex
	n    int
	next http.RoundTripper // reaches the fake player
}

func newFailingCatalogs(t *testing.T) *failingCatalogs {
	return &failingCatalogs{next: transportFor(t)}
}

func (f *failingCatalogs) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Hostname() == "127.0.0.1" {
		return f.next.RoundTrip(req)
	}
	f.mu.Lock()
	f.n++
	f.mu.Unlock()
	return nil, errors.New("no network in this test")
}

// An episode shown without its title (the catalogs did not answer) is sent again a few times while it plays, so a
// title that comes later reaches Discord; then it stops. Without catalog lookups nothing is repeated.
func TestEpisodeWithoutTitleIsAskedAgainWhilePlaying(t *testing.T) {
	t.Parallel()
	inBubble(t, func(t *testing.T) {
		m := newMPC(t)
		e, d, _ := newTestEngine(t, withPort(m.port), shortPause, func(_ *core.Config, o *engine.Options) { o.RecheckAfter = []float64{1, 1, 1} })
		cfg := e.Config()
		cfg.ShowArtwork, cfg.ArtworkWaitMs = true, 50
		e.EditConfig(func(c *core.Config) { *c = cfg })
		e.EditOptions(func(o *engine.Options) { o.HTTPClient = &http.Client{Transport: newFailingCatalogs(t)} })
		m.set(func(m *mpc) { m.file = "Sample.Show.S01E02.mkv"; m.filepath = `C:\Videos\Sample.Show.S01E02.mkv` })
		// A real player's position advances. A fake that stands still reads as a seek after three seconds (a send of
		// its own), which a slow run of this test reached: that was the flake.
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
		e.Start()
		eventually(t, "shown", func() bool { return len(d.list()) > 0 && !isClear(d) })
		sent := func() int { return len(d.list()) }
		first := sent()
		eventually(t, "asked again three times", func() bool { return sent() >= first+3 })
		time.Sleep(time.Second)
		if n := sent(); n != first+3 {
			t.Errorf("sent %d times after the first, want 3", n-first)
		}
	})
}
