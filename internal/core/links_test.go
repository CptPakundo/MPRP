package core

import (
	"strings"
	"testing"
)

// Under the link switch both text lines and the cover open the catalog page; WithoutLinks takes every link out again.
func TestAddLinksAndWithoutLinks(t *testing.T) {
	const page = "https://www.imdb.com/title/tt0000001/"
	art := &Art{URL: page, Poster: "https://img.example/poster.jpg"}
	newActivity := func() *Activity {
		return &Activity{Details: "Sample Show", State: "S01E02 · Episode title", Assets: &Assets{LargeImage: art.Poster}}
	}

	a := newActivity()
	AddLinks(a, &Config{LinkButton: true}, art)
	if a.DetailsURL != page || a.StateURL != page || a.Assets.LargeURL != page || !HasLinks(a) {
		t.Fatalf("links: %+v %+v", a, a.Assets)
	}
	c := WithoutLinks(a)
	if c.DetailsURL != "" || c.StateURL != "" || c.Assets.LargeURL != "" || HasLinks(c) {
		t.Fatalf("WithoutLinks left a link: %+v %+v", c, c.Assets)
	}
	if a.StateURL != page || a.Assets.LargeURL != page {
		t.Fatal("WithoutLinks changed the original")
	}

	off := newActivity()
	AddLinks(off, &Config{LinkButton: false}, art)
	if HasLinks(off) {
		t.Fatalf("links with the switch off: %+v", off)
	}

	empty := &Activity{Details: "Sample Movie"}
	AddLinks(empty, &Config{LinkButton: true}, art)
	if empty.StateURL != "" {
		t.Fatal("a missing state line got a link")
	}
}

// Discord shows two buttons: the second opens another page of the title, never the first one again.
func TestSecondButton(t *testing.T) {
	cfg := DefaultConfig()
	imdb := "https://www.imdb.com/title/tt0000001/"
	cases := []struct {
		name      string
		art       *Art
		letterbox bool
		want      []string // the buttons' labels
	}{
		{"IMDb only", &Art{URL: imdb, URLLabel: "IMDb"}, false, []string{"View on IMDb"}},
		{"Letterboxd and IMDb", &Art{URL: imdb, URLLabel: "IMDb", Letterboxd: "https://letterboxd.com/film/sample-movie/"}, true,
			[]string{"View on Letterboxd", "View on IMDb"}},
		{"AniList with an IMDb id", &Art{URL: "https://anilist.co/anime/1", URLLabel: "AniList", IDs: &ArtIDs{Imdb: "tt0000002"}}, false,
			[]string{"View on AniList", "View on IMDb"}},
		{"TVmaze show with an IMDb id", &Art{URL: "https://www.tvmaze.com/shows/7", URLLabel: "TVmaze", Type: MediaSeries, IDs: &ArtIDs{Imdb: "tt0000003", Tvmaze: "7"}}, false,
			[]string{"View on TVmaze", "View on IMDb"}},
		{"IMDb show with a TVmaze id", &Art{URL: imdb, URLLabel: "IMDb", Type: MediaSeries, IDs: &ArtIDs{Imdb: "tt0000001", Tvmaze: "7"}}, false,
			[]string{"View on IMDb", "View on TVmaze"}},
	}
	for _, c := range cases {
		cfg.LetterboxdLink = c.letterbox
		info := &Info{File: "Sample Movie (2020).mkv", State: 2, Position: 1000, Duration: 6000000, Rate: 1}
		a := BuildActivity(info, &cfg, 1_700_000_000_000, nil, c.art)
		AddLinks(a, &cfg, c.art)
		var got []string
		for _, b := range a.Buttons {
			got = append(got, b.Label)
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: buttons %v, want %v", c.name, got, c.want)
		}
		if len(a.Buttons) == 2 && samePage(a.Buttons[0].URL, a.Buttons[1].URL) {
			t.Errorf("%s: both buttons open %s", c.name, a.Buttons[0].URL)
		}
	}
	off := DefaultConfig()
	off.LinkButton = false
	art := &Art{URL: imdb, Letterboxd: "https://letterboxd.com/film/sample-movie/", IDs: &ArtIDs{Tvmaze: "7"}}
	if u, _ := SecondLink(&off, art); u != "" {
		t.Errorf("linkButton off: second link %q", u)
	}
}
