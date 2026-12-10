package engine_test

import (
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/engine"
)

// songRun starts the engine on a fake mpv that plays a song file; read stands in for reading its tags.
func songRun(t *testing.T, read func(path string) core.Song, mods ...testMod) (*engine.Engine, *disc, *fakeMpv, string) {
	path := filepath.Join(t.TempDir(), "01 - Track.mp3")
	m := newFakeMpv(t, map[string]any{"path": path, "pause": false, "time-pos": 5.0, "duration": 200.0, "speed": 1.0, "idle-active": false})
	mods = append([]testMod{withPort(deadPort(t)), withPipes([]engine.PlayerPipe{{ID: core.Mpv, Path: m.path, Events: true}}), shortPause,
		func(_ *core.Config, o *engine.Options) { o.SongTags = read }}, mods...)
	e, d, _ := newTestEngine(t, mods...)
	e.Start()
	return e, d, m, path
}

// rareChecks leaves a minute between two checks, so that only something that happens can be what starts the next one.
func rareChecks(c *core.Config, o *engine.Options) { c.PollInterval, o.MinPoll = 60000, 0 }

func shownAs(d *disc, name string) func() bool {
	return func() bool { a := lastActivity(d); return a != nil && a["name"] == name }
}

// A read that never comes back (a share that does not answer) holds nothing: the status shows the file name, the
// checks go on with the next files, and no second read is started while the first hangs.
func TestAHungTagReadHoldsNothing(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	var calls atomic.Int32
	e, d, m, path := songRun(t, func(string) core.Song { calls.Add(1); <-release; return core.Song{} })
	eventually(t, "the file name shown", shownAs(d, "01 - Track"))
	for _, name := range []string{"02 - Track.mp3", "03 - Track.mp3", "04 - Track.mp3"} {
		m.set("path", filepath.Join(filepath.Dir(path), name))
	}
	eventually(t, "the last file shown", shownAs(d, "04 - Track"))
	if n := calls.Load(); n != 1 {
		t.Errorf("%d reads started, want the one that hangs", n)
	}
	if e.Status().Player != "mpv" {
		t.Error("the check loop stopped")
	}
}

// A file the tag reader cannot take (it panics) shows its file name; the program goes on.
func TestATagReadThatPanicsShowsTheFileName(t *testing.T) {
	t.Parallel()
	_, d, _, _ := songRun(t, func(string) core.Song { panic("a broken file") })
	eventually(t, "the file name shown", shownAs(d, "01 - Track"))
}

// Tags that come late replace the file name, without waiting for the next check.
func TestLateTagsReplaceTheFileName(t *testing.T) {
	t.Parallel()
	ready := make(chan struct{})
	_, d, _, _ := songRun(t, func(string) core.Song { <-ready; return core.Song{Title: "Sample Song"} }, rareChecks)
	eventually(t, "the file name first", shownAs(d, "01 - Track"))
	close(ready)
	eventually(t, "the tags shown", shownAs(d, "Sample Song"))
}

// With entries on the Never show list a song waits for its tags, which may be listed: a listed artist never shows, not
// even for a moment, and any other song shows once its tags are there.
func TestASongWaitsForItsTagsWhenAListIsToBeChecked(t *testing.T) {
	t.Parallel()
	for _, artist := range []string{"Secret Artist", "Sample Artist"} {
		ready := make(chan struct{})
		e, d, _, _ := songRun(t, func(string) core.Song { <-ready; return core.Song{Title: "Sample Song", Artist: artist} }, rareChecks,
			func(c *core.Config, _ *engine.Options) { c.HideFiles = []string{"secret artist"} })
		eventually(t, "kept off while the tags are read", func() bool { return e.Status().Hidden })
		close(ready)
		if artist == "Sample Artist" {
			eventually(t, "the tags shown", shownAs(d, "Sample Song"))
			continue
		}
		time.Sleep(200 * time.Millisecond)
		if lastActivity(d) != nil || !e.Status().Hidden {
			t.Errorf("a listed artist was shown: %v", lastActivity(d))
		}
	}
}

// A song that plays again after a film or a stop is read again: its tags may have been corrected meanwhile.
func TestTagsAreReadAgainWhenTheSongPlaysAgain(t *testing.T) {
	t.Parallel()
	var title atomic.Value
	title.Store("Old Title")
	_, d, m, path := songRun(t, func(string) core.Song { return core.Song{Title: title.Load().(string)} })
	eventually(t, "the old tags", shownAs(d, "Old Title"))
	m.set("path", filepath.Join(filepath.Dir(path), "Sample Movie (2020).mkv"))
	eventually(t, "the film", func() bool { a := lastActivity(d); return a != nil && a["name"] != "Old Title" })
	title.Store("New Title")
	m.set("path", path)
	eventually(t, "the new tags", shownAs(d, "New Title"))
	m.set("idle-active", true)
	eventually(t, "nothing", func() bool { return isClear(d) })
	title.Store("Newest Title")
	m.set("idle-active", false)
	eventually(t, "the newest tags", shownAs(d, "Newest Title"))
}

// Pause, resume and seek send new statuses but read the file once.
func TestTagsAreReadOncePerFile(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	_, d, m, _ := songRun(t, func(string) core.Song { calls.Add(1); return core.Song{Title: "Sample Song"} })
	eventually(t, "the tags shown", shownAs(d, "Sample Song"))
	sent := len(d.list())
	m.set("pause", true)
	eventually(t, "the pause sent", func() bool { return len(d.list()) > sent })
	sent = len(d.list())
	m.set("pause", false)
	m.set("time-pos", 120.0)
	eventually(t, "the resume and the seek sent", func() bool { return len(d.list()) > sent })
	if n := calls.Load(); n != 1 {
		t.Errorf("%d reads, want 1", n)
	}
}

// A song's own words are on the Never show list's side, also with the title hidden: a listed artist shows nothing.
func TestListedArtistInTheFileShowsNothing(t *testing.T) {
	t.Parallel()
	for _, hideTitle := range []bool{false, true} {
		e, d, _, _ := songRun(t, func(string) core.Song { return core.Song{Title: "Sample Song", Artist: "Secret Artist"} },
			func(c *core.Config, _ *engine.Options) {
				c.HideFiles, c.HideTitle = []string{"secret artist"}, hideTitle
			})
		eventually(t, "hidden", func() bool { return e.Status().Hidden })
		for _, sent := range d.list() {
			if _, has := sent["activity"]; has {
				t.Errorf("hide title %v: a status was sent: %v", hideTitle, sent)
			}
		}
	}
}

// With "Show songs" off a song gives no status and its file is not opened; a video still shows.
func TestSongsOffKeepsSongsOffDiscord(t *testing.T) {
	t.Parallel()
	var opened atomic.Int32
	e, d, _, _ := songRun(t, func(string) core.Song { opened.Add(1); return core.Song{Title: "Sample Song"} },
		func(c *core.Config, _ *engine.Options) { c.ShowSongs = false })
	eventually(t, "hidden", func() bool { return e.Status().Hidden })
	if lastActivity(d) != nil || opened.Load() != 0 {
		t.Errorf("a status was sent (%v) or the file was opened (%d)", lastActivity(d), opened.Load())
	}

	video := newFakeMpv(t, map[string]any{"path": filepath.Join(t.TempDir(), "Sample Movie (2020).mkv"), "pause": false, "time-pos": 5.0, "duration": 200.0, "speed": 1.0, "idle-active": false})
	e, d, _ = newTestEngine(t, withPort(deadPort(t)), withPipes([]engine.PlayerPipe{{ID: core.Mpv, Path: video.path, Events: true}}), shortPause,
		func(c *core.Config, _ *engine.Options) { c.ShowSongs = false })
	e.Start()
	eventually(t, "the video shown", func() bool { return lastActivity(d) != nil && !e.Status().Hidden })
}
