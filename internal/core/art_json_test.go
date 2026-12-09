package core

import (
	"encoding/json"
	"testing"
)

// TestArtMarshalJSON pins the saved shape of an answer: a full one with every field set, and one with the "unknown"
// numbers, which leaves their keys out.
func TestArtMarshalJSON(t *testing.T) {
	full := Art{Type: MediaSeries, Name: "Sample Show", Source: "sample", Split: true, Shift: 3, SeasonName: "Sample Season", SeasonNo: 2,
		Poster: "https://example.com/p.jpg", URL: "https://example.com/s", URLLabel: "Sample", Letterboxd: "https://example.com/lb",
		Year: 2020, Alt: &ArtAlt{English: "Sample Show", Romaji: "Sampuru"}, Info: &ArtInfo{Genres: []string{"Drama"}, Rating: 7.5},
		AniInfo: &ArtInfo{}, Episode: &ArtEpisode{Title: "Sample Episode", Season: 2, Number: 5, Source: "sample"},
		EpInEntry: 4, IDs: &ArtIDs{Imdb: "tt1", Tvmaze: "2", Tmdb: "3", Kitsu: "4"}, ViaRank: true, EntryEps: 12, Special: true}
	bare := Art{Name: "Sample Movie", Year: NA, SeasonNo: NA, EpInEntry: NA, AltChecked: true, LbChecked: true, IDs: &ArtIDs{Tmdb: "3"}}
	for name, c := range map[string]struct {
		art  Art
		want string
	}{
		"full": {full, `{"alt":{"english":"Sample Show","romaji":"Sampuru"},"aniInfo":{"director":null,"genres":[],"rating":null},` +
			`"entryEps":12,"epInEntry":4,"episode":{"absolute":false,"number":5,"season":2,"source":"sample","title":"Sample Episode","via":""},` +
			`"ids":{"imdb":"tt1","kitsu":"4","tmdb":"3","tvmaze":"2"},"info":{"director":null,"genres":["Drama"],"rating":7.5},` +
			`"letterboxd":"https://example.com/lb","name":"Sample Show","poster":"https://example.com/p.jpg","seasonName":"Sample Season",` +
			`"seasonNo":2,"shift":3,"source":"sample","special":true,"split":true,"type":"series","url":"https://example.com/s",` +
			`"urlLabel":"Sample","viaRank":true,"year":2020}`},
		"bare":      {bare, `{"alt":null,"ids":{"tmdb":"3"},"letterboxd":null,"name":"Sample Movie","poster":null,"source":"","url":null,"urlLabel":""}`},
		"year zero": {Art{Name: "Sample Movie", Year: 0, SeasonNo: NA, EpInEntry: NA}, `{"name":"Sample Movie","poster":null,"source":"","url":null,"urlLabel":""}`},
	} {
		b, err := json.Marshal(c.art)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, b, c.want)
		}
	}
}
