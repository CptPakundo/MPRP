package core

import (
	"strings"
	"testing"
	"unicode/utf8"
)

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

// What a song shows, for each of the settings and of the song's tags.
func TestSongActivity(t *testing.T) {
	const file = "01 Sample Artist - Sample Song.flac"
	full := Song{Title: "Sample Song", Artist: "Sample Artist", Album: "Sample Album"}
	for _, c := range []struct {
		name                         string
		song                         Song
		asName                       bool
		playingStyle, paused         bool
		wantName, wantDetails, state string
		wantDisplay                  string
	}{
		{"title as the name", full, true, false, false, "Sample Song", "Sample Artist", "Sample Album", "Sample Artist - Sample Song"},
		{"title as the name, paused", full, true, false, true, "Sample Song", "Sample Artist", "⏸ ▱▱▱▱▱▱▱▱▱▱▱▱ 0:05 / 3:20", "Sample Artist - Sample Song"},
		{"title not the name", full, false, false, false, "", "Sample Artist - Sample Song", "Playing", "Sample Artist - Sample Song"},
		{"the Playing style", full, true, true, false, "", "Sample Artist - Sample Song", "Playing", "Sample Artist - Sample Song"},
		{"a single", Song{Title: "Sample Song", Artist: "Sample Artist", Album: "sample song"}, true, false, false, "Sample Song", "Sample Artist", "", "Sample Artist - Sample Song"},
		{"no artist", Song{Title: "Sample Song", Album: "Sample Album"}, true, false, false, "Sample Song", "Sample Album", "", "Sample Song"},
		{"no album", Song{Title: "Sample Song", Artist: "Sample Artist"}, true, false, false, "Sample Song", "Sample Artist", "", "Sample Artist - Sample Song"},
		{"no title tag", Song{Artist: "Sample Artist", Album: "Sample Album"}, true, false, false, "01 Sample Artist - Sample Song", "Sample Artist", "Sample Album", "01 Sample Artist - Sample Song"},
		{"an artist but no title tag, title not the name", Song{Artist: "Sample Artist"}, false, false, false, "", "01 Sample Artist - Sample Song", "Playing", "01 Sample Artist - Sample Song"},
		{"no tags", Song{}, true, false, false, "01 Sample Artist - Sample Song", "", "", "01 Sample Artist - Sample Song"},
		{"no tags, title not the name", Song{}, false, false, false, "", "01 Sample Artist - Sample Song", "Playing", "01 Sample Artist - Sample Song"},
	} {
		cfg := DefaultConfig()
		cfg.TitleAsName = c.asName
		if c.playingStyle {
			cfg.ActivityType = ActivityPlaying
		}
		info := NewInfo(file, "", "", StatePlaying, 5000, 200000, 1)
		if c.paused {
			info.State = StatePaused
		}
		info.Song = &c.song
		a, display := SongActivity(info, &cfg, 1_000_000)
		if a == nil {
			t.Fatalf("%s: no activity", c.name)
		}
		wantType := activityListening
		if c.playingStyle {
			wantType = 0 // the classic style is left alone
		}
		if a.Type != wantType || a.Name != c.wantName || a.Details != c.wantDetails || a.State != c.state || display != c.wantDisplay {
			t.Errorf("%s: type %d name %q details %q state %q display %q; want type %d, %q, %q, %q, %q", c.name, a.Type, a.Name,
				a.Details, a.State, display, wantType, c.wantName, c.wantDetails, c.state, c.wantDisplay)
		}
	}
}

// A song is made one way, whoever read it: clean, short, artists joined.
func TestNewSong(t *testing.T) {
	long := strings.Repeat("x", 5000)
	many := make([]string, 1000)
	for i := range many {
		many[i] = long
	}
	got := NewSong(" Sample\r\n\x00Song\t ", []string{"Artist One", "", "Artist\x07 Two", "bad \xff text"}, long)
	if want := (Song{Title: "Sample Song", Artist: "Artist One, Artist Two", Album: long[:maxSongText]}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	if s := NewSong("", many, ""); len(s.Artist) > maxSongText {
		t.Errorf("1000 long artists make %d bytes", len(s.Artist))
	}
	if s := NewSong(strings.Repeat("é", 300), nil, ""); len(s.Title) > maxSongText || !utf8.ValidString(s.Title) {
		t.Errorf("a cut inside a letter: %q", s.Title)
	}
}

// What is a song: the player says so, or the file ends like music.
func TestIsSong(t *testing.T) {
	for _, c := range []struct {
		info *Info
		want bool
	}{
		{&Info{File: "01 Track.flac"}, true},
		{&Info{File: "Sample Movie (2020).mkv"}, false},
		{&Info{File: "Sample Book.m4b"}, true},
		{&Info{File: "Sample Track.mp2"}, true},
		{&Info{File: "Sample Radio", Song: &Song{}}, true}, // Kodi's radio has no music ending
		{&Info{File: "Sample Movie.mkv", Song: &Song{}}, true},
	} {
		if got := c.info.IsSong(); got != c.want {
			t.Errorf("%+v: %v", c.info, got)
		}
	}
}

// A new song on the same address (radio) is a change; the same song is not.
func TestNeedsUpdateSeesANewSong(t *testing.T) {
	at := func(song *Song) *Info {
		return &Info{File: "Sample Radio", State: StatePlaying, Position: 1000, Rate: 1, Song: song}
	}
	_, prev := NeedsUpdate(nil, at(&Song{Title: "One"}), 0)
	if changed, _ := NeedsUpdate(prev, at(&Song{Title: "One"}), 1000); changed {
		t.Error("the same song is not a change")
	}
	if changed, _ := NeedsUpdate(prev, at(&Song{Title: "Two"}), 1000); !changed {
		t.Error("a new song is a change")
	}
	_, prev = NeedsUpdate(nil, at(nil), 0)
	if changed, _ := NeedsUpdate(prev, at(&Song{}), 1000); changed {
		t.Error("an empty song is none")
	}
}

// Ordinary titles come out as they went in; direction marks and a key in an address do not.
func TestSongTextCleaning(t *testing.T) {
	for _, same := range []string{"Why?", "Is This It? (Sample)", "#1 Sample", "Song #2", "will.i.sample", "R.E.S.", "AC/DC", "Sample: Part 1 / 2"} {
		if got := NewSong(same, []string{same}, same); got.Title != same || got.Artist != same || got.Album != same {
			t.Errorf("%q came out as %+v", same, got)
		}
	}
	for in, want := range map[string]string{
		"Sample\u202eSong":   "SampleSong",
		"\ufeffSample Song":  "Sample Song",
		"\u2066Sample\u2069": "Sample",
		"Live at https://me:SECRET@radio.example/live?token=SECRET now": "Live at https://radio.example/live now",
		"smb://me:SECRET@nas/music":                                     "smb://nas/music",
		"Live (https://me:SECRET@radio.example/live?token=SECRET)":      "Live (https://radio.example/live",
		"url=https://radio.example/live?token=SECRET":                   "url=https://radio.example/live",
		"AB\u200fCD \u202eSample\ufeff":                                 "ABCD Sample",
	} {
		if got := NewSong(in, nil, "").Title; got != want {
			t.Errorf("%q came out as %q, want %q", in, got, want)
		}
	}
}
