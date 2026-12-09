package core

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
)

func TestMatchesHideList(t *testing.T) {
	const file = "Some.Show.S01E02.720p.mkv"
	const dir = `D:\Videos\Private\Season 1`
	yes := []string{
		"private",                // a folder name, any case
		`D:\Videos\Private`,      // a folder path, with backslashes
		"d:/videos/private/",     // the same with slashes and a trailing slash
		"some.show",              // part of the file name
		"SEASON 1",               // case does not matter
		"*.mkv",                  // wildcard on the file name
		"some.show.s??e02.*",     // ? and * together
		"d:/videos/*/season 1/*", // wildcard on the whole path
		"*private*",              // wildcard on the path
		"  private  ",            // spaces around an entry are ignored
	}
	for _, e := range yes {
		if !MatchesHideList(file, dir, []string{"unrelated", e}) {
			t.Errorf("entry %q should match %s\\%s", e, dir, file)
		}
	}
	// none of these match (a wildcard must match the whole file name or the whole path)
	for _, e := range []string{"", "   ", "public", `D:\Videos\Public`, "*.mp4", "some.other*", "s01e03", "*season 2*", "e:/videos"} {
		if MatchesHideList(file, dir, []string{e}) {
			t.Errorf("entry %q must not match", e)
		}
	}
	if MatchesHideList(file, dir, nil) || MatchesHideList("", dir, []string{"private"}) {
		t.Error("an empty list, or no file, never matches")
	}
	// a file with no known folder is still matched on its name
	if !MatchesHideList(file, "", []string{"s01e02"}) || MatchesHideList(file, "", []string{"private"}) {
		t.Error("matching without a folder")
	}
}

func TestWildMatch(t *testing.T) {
	cases := []struct {
		p, s string
		want bool
	}{
		{"*", "", true}, {"*", "abc", true}, {"a*c", "abc", true}, {"a*c", "ac", true}, {"a*c", "abd", false},
		{"a?c", "abc", true}, {"a?c", "ac", false}, {"*b*", "abc", true}, {"*b*", "ac", false}, {"a**c", "abbbc", true},
		{"abc", "abc", true}, {"abc", "abcd", false}, {"", "", true}, {"", "a", false}, {"?", "é", true},
	}
	for _, c := range cases {
		if got := wildMatch(c.p, c.s); got != c.want {
			t.Errorf("wildMatch(%q, %q) = %v, want %v", c.p, c.s, got, c.want)
		}
	}
}

func TestHiddenActivityRevealsNothing(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ShowArtwork, cfg.RichInfo, cfg.LinkButton, cfg.TitleAsName = true, true, true, true
	const secret = "Very.Private.Show.S03E04.1080p"
	for _, state := range []int{2, 1} {
		info := &Info{File: secret + ".mkv", Dir: []string{"SecretFolder", "Videos"}, FullDir: `D:\Videos\SecretFolder`, State: state, Position: 600000, Duration: 2700000, Rate: 1}
		a := HiddenActivity(info, &cfg, 1_700_000_000_000)
		if a == nil {
			t.Fatalf("state %d: nil activity", state)
		}
		b, _ := json.Marshal(a)
		js := strings.ToLower(string(b))
		for _, leak := range []string{"private", "secret", "show", "s03e04", "1080p", ".mkv", "videos", "http"} {
			if strings.Contains(js, leak) {
				t.Errorf("state %d: the hidden status mentions %q: %s", state, leak, b)
			}
		}
		if a.Details != "Watching a video" || len(a.Buttons) != 0 {
			t.Errorf("state %d: details=%q buttons=%v", state, a.Details, a.Buttons)
		}
		if a.Assets == nil || a.Assets.LargeImage != cfg.LargeImageKey {
			t.Errorf("state %d: only the app's own asset key may be used: %+v", state, a.Assets)
		}
		if state == 2 && (a.Timestamps == nil || a.Timestamps.End == 0) {
			t.Errorf("a playing hidden status should still show progress: %+v", a.Timestamps)
		}
	}
	if HiddenActivity(nil, &cfg, 0) != nil {
		t.Error("nil info, nil activity")
	}
	// nothing is built for a stopped player, just like the normal status
	if HiddenActivity(&Info{File: "x.mkv", State: 0}, &cfg, 0) != nil {
		t.Error("a stopped player has no status")
	}
}

func TestIsAudioFile(t *testing.T) {
	for file, want := range map[string]bool{
		"Sample Artist - Sample Song.flac":                  true,
		`C:\Music\Sample Song.MP3`:                          true,
		"https://example.com/stream/song.opus?token=abc#t1": true,
		"Sample Movie (2020).mkv":                           false,
		"Sample Show S01E02.mp4":                            false,
		"Sample Show - S01E02 - Title":                      false,
		"/music.flac/Sample Movie":                          false,
		"":                                                  false,
	} {
		if got := IsAudioFile(file); got != want {
			t.Errorf("IsAudioFile(%q) = %v, want %v", file, got, want)
		}
	}
}

func TestStreamName(t *testing.T) {
	for in, want := range map[string]string{
		"video.mp4?token=abc123":                "video.mp4",
		"https://example.com/v.mp4?token=x#t=5": "https://example.com/v.mp4",
		"video.mp4#frag":                        "video.mp4",
		"Sample Movie (2020)":                   "Sample Movie (2020)",
		"?token=abc123":                         "?token=abc123",
		"":                                      "",
	} {
		if got := StreamName(in); got != want {
			t.Errorf("StreamName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMusicMedia(t *testing.T) {
	for file, want := range map[string]string{
		`D:\Music\01 Sample Artist - Sample Song.flac`: "01 Sample Artist - Sample Song",
		"/music/Sample_Artist_-_Sample_Song.mp3":       "Sample Artist - Sample Song",
		"https://example.com/radio/stream.ogg?token=x": "stream",
		".mp3": ".mp3",
	} {
		if got := MusicMedia(file); got.Title != want || got.Display != want || got.IsEpisode {
			t.Errorf("MusicMedia(%q) = %q / %q (episode %v), want %q", file, got.Title, got.Display, got.IsEpisode, want)
		}
	}
	a := &Activity{Type: 3}
	if Listening(a); a.Type != 2 {
		t.Errorf("Listening: type %d", a.Type)
	}
	p := &Activity{} // the classic Playing style stays as it is
	if Listening(p); p.Type != 0 {
		t.Errorf("Listening changed a Playing activity: %d", p.Type)
	}
}

// TestHiddenActivityIsTheSameForEveryTitle: with every option that adds a name, text, link or cover switched on, the
// hidden status of two different files is the same, and has no button, link or cover but the app's own image.
func TestHiddenActivityIsTheSameForEveryTitle(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ShowArtwork, cfg.RichInfo, cfg.LinkButton, cfg.TitleAsName = true, true, true, true
	cfg.EpisodeInDetails, cfg.CatalogTitle, cfg.ShowRemainingTime = true, true, true
	cfg.StreamTitle, cfg.TextLines = StreamAlways, TextLinesCustom
	const now = 1_700_000_000_000
	for _, state := range []int{StatePlaying, StatePaused} {
		mk := func(file string, dir []string) *Info {
			return &Info{File: file, Dir: dir, FullDir: `D:\Sample`, State: state, Position: 600_000, Duration: 2_700_000, Rate: 1}
		}
		a := HiddenActivity(mk("Sample Show S01E02.mkv", []string{"Sample Folder"}), &cfg, now)
		b := HiddenActivity(mk("Sample Movie (2020).mp4", nil), &cfg, now)
		if a == nil || b == nil {
			t.Fatalf("state %d: no activity", state)
		}
		if mustJSON(a) != mustJSON(b) {
			t.Errorf("state %d: the hidden status depends on the file:\n%s\n%s", state, mustJSON(a), mustJSON(b))
		}
		if a.Buttons != nil {
			t.Errorf("state %d: buttons %v", state, a.Buttons)
		}
		if a.Assets == nil || *a.Assets != (Assets{LargeImage: cfg.LargeImageKey, LargeText: clipText(cfg.AppName)}) {
			t.Errorf("state %d: only the app's own image may show: %+v", state, a.Assets)
		}
		if a.DetailsURL != "" || a.StateURL != "" || a.Name != cfg.AppName && a.Name != "" {
			t.Errorf("state %d: name or links: %+v", state, a)
		}
	}
}

// The window gets each service's id, label, use and host, nothing more: the match name, the address and the key rule
// stay in the program. Every service has a match name and an address (the host filter and Run a check read it).
func TestSourcesSendTheWindowOnlyWhatItShows(t *testing.T) {
	b, err := json.Marshal(Sources)
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]string
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(Sources) {
		t.Fatalf("the window gets %d services, want %d", len(got), len(Sources))
	}
	for i, s := range Sources {
		want := map[string]string{"id": s.ID, "label": s.Label, "used": s.Used, "host": s.Host}
		if !maps.Equal(got[i], want) {
			t.Errorf("%s: the window gets %v, want %v", s.ID, got[i], want)
		}
		if s.Name == "" || s.Base == nil {
			t.Errorf("%s has no match name or no address", s.ID)
		}
		if o, ok := SourceOf(s.ID); !ok || o.Name != s.Name {
			t.Errorf("SourceOf(%q) = %q, %v", s.ID, o.Name, ok)
		}
	}
	if SourceUsable(SrcTMDB, &Config{}) || !SourceUsable(SrcTMDB, &Config{TmdbAPIKey: "k"}) {
		t.Error("TMDB is usable only with a key")
	}
	if !SourceUsable(SrcTVmaze, &Config{}) || SourceUsable("nothing", &Config{}) {
		t.Error("a service without a rule is always usable, an unknown one never")
	}
}

// A stream's signed address must reach neither the name nor the folder names: MPC-HC and MPC-BE report the address as
// it is, where a query may hold a "/". A local path keeps its "#" and "?", which are legal in file names.
func TestParseVariablesCutsAStreamsQuery(t *testing.T) {
	page := func(file, path, dir string) string {
		return `<p id="file">` + file + `</p><p id="filepath">` + path + `</p><p id="filedir">` + dir +
			`</p><p id="state">2</p><p id="position">1000</p><p id="duration">60000</p><p id="playbackrate">1</p>`
	}
	const secret = "SECRET123"
	for _, c := range []struct{ name, file, path, dir, wantFile, wantDir string }{
		{"query on the name", "Sample.Show.S01E02.mkv?X-Token=" + secret, "http://media.example/parts/1/Sample.Show.S01E02.mkv?X-Token=" + secret,
			"", "Sample.Show.S01E02.mkv", "http://media.example/parts/1"},
		{"the tail of a query with a slash", "b", "http://media.example/parts/Sample.Show.S01E02.mkv?sig=" + secret + "/b",
			"", "Sample.Show.S01E02.mkv", "http://media.example/parts"},
		{"a query that holds slashes does not make folders", "x", "http://media.example/Sample.mkv?p=/" + secret + "/x/y",
			"http://media.example/Sample.mkv?p=/" + secret + "/x", "Sample.mkv", "http://media.example"},
		{"a fragment", "Sample.mkv#t=" + secret, "https://media.example/v/Sample.mkv#t=" + secret, "", "Sample.mkv", "https://media.example/v"},
		{"a playlist with a query only", "stream.m3u8?token=" + secret, "https://media.example/live/stream.m3u8?token=" + secret,
			"", "stream.m3u8", "https://media.example/live"},
		{"the address in the file only", "https://media.example/v/Sample.mkv?token=" + secret, "", "", "Sample.mkv", ""},
		{"nothing but a query after the server", "?token=" + secret, "https://media.example/?token=" + secret, "", "", "https://media.example"},
		{"a name from the player is kept", "Sample Show S01E02.mkv", "https://media.example/v/Sample%20Show%20S01E02.mkv?t=" + secret,
			"", "Sample Show S01E02.mkv", "https://media.example/v"},
		{"the address in the folder only", "Sample.mkv", "", "https://media.example/v?token=" + secret, "Sample.mkv", "https://media.example/v"},
		// local paths: nothing is cut
		{"a local name with # and ?", "Show #1?.mkv", `D:\Videos\Sample Show\Show #1?.mkv`, `D:\Videos\Sample Show`, "Show #1?.mkv", `D:\Videos\Sample Show`},
		{"a local folder with #", "02.mkv", `D:\Videos\Show #1\02.mkv`, `D:\Videos\Show #1`, "02.mkv", `D:\Videos\Show #1`},
	} {
		in := ParseVariables(page(c.file, c.path, c.dir))
		if in == nil {
			t.Fatalf("%s: not read", c.name)
		}
		if in.File != c.wantFile || in.FullDir != c.wantDir {
			t.Errorf("%s: file %q dir %q, want %q and %q", c.name, in.File, in.FullDir, c.wantFile, c.wantDir)
		}
		for _, d := range in.Dir {
			if strings.Contains(d, secret) {
				t.Errorf("%s: folder name %q holds the token", c.name, d)
			}
		}
		cfg := DefaultConfig()
		if a := BuildActivity(in, &cfg, 1_700_000_000_000, nil, nil); a != nil {
			if b, _ := json.Marshal(a); strings.Contains(string(b), secret) {
				t.Errorf("%s: the status holds the token: %s", c.name, b)
			}
		}
	}
}

func TestStreamAddressAndTail(t *testing.T) {
	for _, c := range []struct{ in, cut, tail string }{
		{"http://h/a/b.mkv?x=1#y", "http://h/a/b.mkv", "b.mkv"},
		{"http://h/a/b.mkv#y?x=1", "http://h/a/b.mkv", "b.mkv"},
		{"http://h/a/", "http://h/a/", "a"},
		{"http://h", "http://h", ""},
		{"https://h/?t=1", "https://h/", ""},
	} {
		if got := StreamAddress(c.in); got != c.cut {
			t.Errorf("StreamAddress(%q) = %q, want %q", c.in, got, c.cut)
		}
		if got := StreamTail(c.in); got != c.tail {
			t.Errorf("StreamTail(%q) = %q, want %q", c.in, got, c.tail)
		}
	}
}

func TestStreamAddressLeavesLocalNamesAlone(t *testing.T) {
	for _, p := range []string{`D:\Videos\Show #1?.mkv`, "/home/x/Show #1?.mkv", "Show #1?.mkv"} {
		if got := StreamAddress(p); got != p {
			t.Errorf("StreamAddress(%q) = %q", p, got)
		}
	}
}
