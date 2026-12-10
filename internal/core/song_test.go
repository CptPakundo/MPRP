package core

import "testing"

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
		{"no title tag", Song{Artist: "Sample Artist", Album: "Sample Album"}, true, false, false, "01 Sample Artist - Sample Song", "Sample Artist", "Sample Album", "Sample Artist - 01 Sample Artist - Sample Song"},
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
		a, display := SongActivity(info, &cfg, 1_000_000, c.song)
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
