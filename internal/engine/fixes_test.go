package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/artwork"
	"github.com/CptPakundo/MPRP/internal/core"
)

// What the Fix this match dialog starts from names the file but never its folder; a fix's offset moves the numbers
// the card shows and the catalogs are asked; a fix for the file wins over one for its title.
func TestBuildWithAFix(t *testing.T) {
	cfg := core.DefaultConfig()
	cfg.ArtworkSources, cfg.EpisodeSources, cfg.EpisodeTitles = []string{}, []string{}, false // nothing is asked online
	cfg.MatchFixes = []core.MatchFix{
		{Match: "Sample Show", Cover: "https://img.example/show.jpg", EpisodeOffset: 12},
		{Match: "Sample.Show.S01E03.mkv", File: true, Cover: "https://img.example/three.jpg"},
	}
	art := artwork.New(&cfg, artwork.Options{})
	info := &core.Info{File: "Sample.Show.S01E02.mkv", Dir: []string{"Season 1"}, FullDir: "/videos/private/Season 1", State: 2, Duration: 1500000, Rate: 1, Player: "MPC-HC"}
	b := buildActivity(info, &cfg, art, nil, time.Now())
	if b.match == nil || b.match.File != "Sample.Show.S01E02.mkv" || b.match.Title != "Sample Show" || b.match.Season != 1 || b.match.Episode != 2 || !b.match.Fixed || b.match.Now != "your image" {
		t.Fatalf("match: %+v", b.match)
	}
	if b.activity.Assets == nil || b.activity.Assets.LargeText != "Season 1, Episode 14" || b.activity.Assets.LargeImage != "https://img.example/show.jpg" {
		t.Errorf("the offset should move the badge: %+v", b.activity.Assets)
	}
	if why := strings.Join(b.why, "\n"); !strings.Contains(why, "looked up as S01E14") || strings.Contains(why, "private") {
		t.Errorf("why:\n%s", why)
	}

	info.File = "Sample.Show.S01E03.mkv"
	b = buildActivity(info, &cfg, art, nil, time.Now())
	if b.activity.Assets.LargeImage != "https://img.example/three.jpg" || b.activity.Assets.LargeText != "Season 1, Episode 3" {
		t.Errorf("the file fix should win (and has no offset): %+v", b.activity.Assets)
	}

	info.File = "sample song.mp3"
	if b = buildActivity(info, &cfg, art, nil, time.Now()); b.match != nil {
		t.Errorf("a song has nothing to fix: %+v", b.match)
	}
	cfg.HideTitle = true
	info.File = "Sample.Show.S01E02.mkv"
	if b = buildActivity(info, &cfg, art, nil, time.Now()); b.match != nil {
		t.Errorf("a hidden title has nothing to fix: %+v", b.match)
	}
	info.File = "sample song.mp3"
	if b = buildActivity(info, &cfg, art, nil, time.Now()); b.activity.Details != "Listening to music" || b.display != "Music (title hidden)" {
		t.Errorf("a hidden song is named: %+v, %q", b.activity, b.display)
	}
}

func TestDiscNamesItself(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	stream := filepath.Join(root, "BDMV", "STREAM")
	meta := filepath.Join(root, "BDMV", "META", "DL")
	for _, d := range []string{stream, meta} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dirs := []string{"STREAM", "BDMV"} // a disc at a drive's root: nothing above BDMV
	cfg := core.DefaultConfig()

	// No bdmt file (and a temporary folder is no volume root): nothing is added, the number stays junk.
	if got := discDirs(dirs, stream, nil); len(got) != 2 {
		t.Fatalf("no disc name expected, got %q", got)
	}

	write := func(name, title string) {
		x := `<?xml version="1.0" encoding="utf-8"?><disclib><di:discinfo><di:title><di:name>` + title + `</di:name></di:title></di:discinfo></disclib>`
		if err := os.WriteFile(filepath.Join(meta, name), []byte(x), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("bdmt_fra.xml", "Exemple de film")
	write("bdmt_eng.xml", "Sample Movie &amp; Friends")
	got := discDirs(dirs, stream, nil)
	if len(got) != 3 || got[2] != "Sample Movie & Friends" {
		t.Fatalf("the English bdmt title should be added: %q", got)
	}
	if m := core.ParseMedia("00062.m2ts", &cfg, got); m.Title != "Sample Movie & Friends" || m.Junk {
		t.Fatalf("the disc's name should be the title: %+v", m)
	}

	// The engine keeps the name for a while, so an optical drive is not read at every check.
	var f folderNames
	if f.discName(root) != "Sample Movie & Friends" {
		t.Fatal("first read")
	}
	write("bdmt_eng.xml", "Another Title")
	if f.discName(root) != "Sample Movie & Friends" {
		t.Fatal("the name should be kept for a minute")
	}

	// A DVD, and folders that are not a disc's root, are handled too.
	if r, ok := discRoot([]string{"VIDEO_TS"}, filepath.Join(root, "VIDEO_TS")); !ok || r != root {
		t.Fatalf("a DVD's root: %q %v", r, ok)
	}
	if _, ok := discRoot([]string{"STREAM", "BDMV", "Sample Movie"}, stream); ok {
		t.Fatal("a disc inside a named folder is named by that folder, not read")
	}
}
