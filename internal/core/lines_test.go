package core

import (
	"encoding/json"
	"os"

	"testing"
)

// linesTable is testdata/lines.json, which the page's test reads too (internal/assets): the page's sample and the card
// must fill a line the same way.
type linesTable struct {
	Values map[string]map[string]string `json:"values"`
	Cases  []struct {
		Values, Tpl, Want string
	} `json:"cases"`
}

func TestExpandFollowsTheSharedTable(t *testing.T) {
	b, err := os.ReadFile("testdata/lines.json")
	if err != nil {
		t.Fatal(err)
	}
	var tab linesTable
	if err := json.Unmarshal(b, &tab); err != nil {
		t.Fatal(err)
	}
	if len(tab.Cases) < 10 {
		t.Fatalf("only %d cases", len(tab.Cases))
	}
	for _, c := range tab.Cases {
		vals, ok := tab.Values[c.Values]
		if !ok {
			t.Fatalf("no values %q", c.Values)
		}
		if got := Expand(c.Tpl, vals); got != c.Want {
			t.Errorf("Expand(%q) = %q, want %q", c.Tpl, got, c.Want)
		}
		if u16len(Expand(c.Tpl, vals)) > 128 {
			t.Errorf("Expand(%q) is longer than 128", c.Tpl)
		}
	}
}

// sample: an episode with a catalog title and info, and a film, as the design's table has them.
func sampleEpisode() (*Info, *Art) {
	info := &Info{File: "Sample.Show.S01E02.mkv", State: 2, Position: 60000, Duration: 2700000, Rate: 1}
	art := NewArt()
	art.Type, art.Name, art.Source, art.Poster = MediaSeries, "Sample Show", "TVmaze", "https://img.example/show.jpg"
	art.Info = &ArtInfo{Genres: []string{"Drama", "Comedy"}, Rating: 8.3}
	art.Episode = &ArtEpisode{Title: "Sample Episode", Season: 1, Number: 2, Source: "TVmaze"}
	return info, art
}

func sampleMovie() (*Info, *Art) {
	info := &Info{File: "Sample.Movie.2020.mkv", State: 2, Position: 60000, Duration: 6730000, Rate: 1}
	art := NewArt()
	art.Type, art.Name, art.Source, art.Poster, art.Year = MediaMovie, "Sample Movie", "Cinemeta", "https://img.example/movie.jpg", 2020
	art.Info = &ArtInfo{Genres: []string{"Drama", "Comedy"}, Rating: 7.1, Director: "Sample Name"}
	return info, art
}

func withLines(mode TextLines, custom map[string]string) Config {
	cfg := DefaultConfig()
	cfg.AppName = "VLC media player"
	cfg.TextLines = mode
	if custom != nil {
		cfg.CustomLines = custom
	}
	return cfg
}

func TestTextLinesPresets(t *testing.T) {
	cases := []struct {
		mode                          TextLines
		epDetails, epState            string
		mvDetails, mvState, mvLargeTx string
	}{
		{TextLinesStandard, "Sample Episode", "Drama, Comedy · ★ 8.3", "2020 · Drama, Comedy", "★ 7.1 · Dir. Sample Name", "Sample Movie (2020)"},
		{TextLinesShort, "S01E02 · Sample Episode", "", "2020", "Dir. Sample Name", "Sample Movie (2020)"},
		{TextLinesDetailed, "S01E02 · Sample Episode", "Drama, Comedy · ★ 8.3 · on VLC media player", "2020 · Drama, Comedy · 1:52:10", "★ 7.1 · Dir. Sample Name · on VLC media player", "Sample Movie (2020)"},
		{"something new", "Sample Episode", "Drama, Comedy · ★ 8.3", "2020 · Drama, Comedy", "★ 7.1 · Dir. Sample Name", "Sample Movie (2020)"}, // read as Standard
	}
	for _, c := range cases {
		cfg := withLines(c.mode, nil)
		info, art := sampleEpisode()
		a := BuildActivity(info, &cfg, 1_700_000_000_000, nil, art)
		if a.Name != "Sample Show" || a.Details != c.epDetails || a.State != c.epState {
			t.Errorf("%s episode: name %q, details %q, state %q", c.mode, a.Name, a.Details, a.State)
		}
		if a.Assets == nil || a.Assets.LargeText != "Season 1, Episode 2" {
			t.Errorf("%s episode: the cover text must stay the badge's: %+v", c.mode, a.Assets)
		}
		info, art = sampleMovie()
		a = BuildActivity(info, &cfg, 1_700_000_000_000, nil, art)
		if a.Name != "Sample Movie" || a.Details != c.mvDetails || a.State != c.mvState || a.Assets.LargeText != c.mvLargeTx {
			t.Errorf("%s film: name %q, details %q, state %q, cover %q", c.mode, a.Name, a.Details, a.State, a.Assets.LargeText)
		}
	}
}
