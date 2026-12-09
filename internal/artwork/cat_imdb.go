// IMDb: its ids and addresses, and the cover search and pinned pages through its own search-box backend.

package artwork

import (
	"slices"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/jsre"
)

// catIMDb: IMDb's own search-box backend (unofficial, keyless). It finds titles Cinemeta's search misses.
var catIMDb = &Catalog{
	ID: core.SrcIMDb, Label: core.NameIMDb, Types: []core.MediaKind{core.MediaMovie, core.MediaSeries}, TrustAlias: true, Ranked: true,
	Search: imdbSearch, page: imdbPage,
}

var (
	reTT     = re(`^tt\d+$`, "")
	reShard  = re(`^[a-z0-9]`, "")
	reImdbID = re(`imdb\.com/title/(tt\d+)`, "")
)

func imdbURL(id string) string {
	if reTT.Test(id) {
		return "https://www.imdb.com/title/" + id + "/"
	}
	return ""
}

func imdbIDFrom(url string) string {
	if m := reImdbID.Exec(url); m != nil {
		return m.Str(1)
	}
	return ""
}

// imdbSearch finds movies or shows by name (the cover side; IMDb has no episode side).
func imdbSearch(a *Artwork, typ core.MediaKind, query string, media *core.Media) ([]*Cand, error) {
	q := jsre.ToLower(plain(query))
	shard := "x"
	if reShard.Test(q) {
		shard = firstRune(q)
	}
	j, err := a.net.getJSON(a.cfg.ImdbSuggestBase+"/suggestion/"+shard+"/"+encURI(q)+".json", reqInit{})
	if err != nil {
		return nil, err
	}
	want := []string{"movie", "feature", "tvMovie", "video", "tvSpecial", "tvShort", "short"}
	if typ == core.MediaSeries {
		want = []string{"tvSeries", "tvMiniSeries"}
	}
	var list []*Cand
	for _, d := range asArr(get(j, "d")) {
		qid := str(get(d, "qid"))
		if !slices.Contains(want, qid) {
			continue
		}
		list = append(list, imdbCand(d))
	}
	if len(list) > 0 {
		qw := map[string]bool{}
		for _, w := range words(query) {
			qw[w] = true
		}
		some := false
		for _, w := range words(list[0].l0) {
			if qw[w] {
				some = true
			}
		}
		if !some {
			list[0].ViaAlias = true
		}
	}
	return list, nil
}

// imdbPage reads a pinned IMDb page: the search-box backend answers an IMDb id as a search for it.
func imdbPage(a *Artwork, e core.Entry) (core.MediaKind, *Cand, error) {
	if e.Catalog != core.SrcIMDb {
		return "", nil, nil
	}
	j, err := a.net.getJSON(a.cfg.ImdbSuggestBase+"/suggestion/t/"+e.ID+".json", reqInit{})
	for _, d := range asArr(get(j, "d")) {
		if str(get(d, "id")) != e.ID {
			continue
		}
		typ := core.MediaMovie
		if q := str(get(d, "qid")); q == "tvSeries" || q == "tvMiniSeries" {
			typ = core.MediaSeries
		}
		return typ, imdbCand(d), nil
	}
	return "", nil, err
}

// imdbCand reads one IMDb suggestion.
func imdbCand(d any) *Cand {
	c := &Cand{Titles: nonEmptyTitles(get(d, "l")), Year: yearNum(get(d, "y")), URL: imdbURL(str(get(d, "id"))), URLLabel: "IMDb"}
	if truthy(get(d, "i")) {
		c.Poster = str(get(d, "i", "imageUrl"))
	}
	c.l0 = tmpl(get(d, "l"))
	return c
}
