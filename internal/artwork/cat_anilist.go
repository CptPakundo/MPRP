// AniList: the cover search for anime, pinned pages, and its candidates.

package artwork

import (
	"strconv"

	"github.com/CptPakundo/MPRP/internal/core"
)

const (
	// anilistPerPage is how many entries one AniList search asks for.
	anilistPerPage = 25
)

// catAniList: anime, keyless GraphQL. It matches romaji, English and native titles plus synonyms.
var catAniList = &Catalog{
	ID: core.SrcAniList, Label: core.NameAniList, Types: []core.MediaKind{core.MediaMovie, core.MediaSeries}, Earliest: true, anime: true,
	Search: anilistSearch, page: anilistPage,
}

// anilistFields are the fields asked of each AniList entry.
const anilistFields = "siteUrl format episodes duration genres averageScore startDate { year } title { romaji english native } synonyms coverImage { large } " +
	"staff(perPage: 8, sort: RELEVANCE) { edges { role node { name { full } } } }"

// anilistSearch finds anime by name (the cover side; AniList has no episode side).
func anilistSearch(a *Artwork, typ core.MediaKind, query string, media *core.Media) ([]*Cand, error) {
	gql := "query ($s: String!) { Page(perPage: " + strconv.Itoa(anilistPerPage) + ") { media(search: $s, type: ANIME, sort: SEARCH_MATCH) { " + anilistFields + " } } }"
	body := jsonString(struct {
		Query     string            `json:"query"`
		Variables map[string]string `json:"variables"`
	}{gql, map[string]string{"s": query}})
	j, err := a.net.getJSON(a.cfg.AnilistURL, reqInit{Method: "POST", Headers: map[string]string{"Content-Type": "application/json", "Accept": "application/json"}, Body: body})
	if err != nil {
		return nil, err
	}
	var out []*Cand
	for _, m := range asArr(get(j, "data", "Page", "media")) {
		if wrongKind(typ, get(m, "format") == "MOVIE") {
			continue
		}
		out = append(out, anilistCand(m))
	}
	return out, nil
}

// anilistPage reads a pinned AniList page by the entry's id.
func anilistPage(a *Artwork, e core.Entry) (core.MediaKind, *Cand, error) {
	if e.Catalog != core.SrcAniList {
		return "", nil, nil
	}
	id, _ := strconv.Atoi(e.ID)
	body := jsonString(struct {
		Query     string         `json:"query"`
		Variables map[string]int `json:"variables"`
	}{"query ($id: Int) { Media(id: $id, type: ANIME) { " + anilistFields + " } }", map[string]int{"id": id}})
	j, err := a.net.getJSON(a.cfg.AnilistURL, reqInit{Method: "POST", Headers: map[string]string{"Content-Type": "application/json", "Accept": "application/json"}, Body: body})
	if err != nil {
		return "", nil, err
	}
	if m := get(j, "data", "Media"); truthy(get(m, "siteUrl")) {
		typ := core.MediaSeries
		if get(m, "format") == "MOVIE" {
			typ = core.MediaMovie
		}
		return typ, anilistCand(m), nil
	}
	return "", nil, nil
}

// anilistCand reads one AniList entry.
func anilistCand(m any) *Cand {
	titles := nonEmptyTitles(get(m, "title", "romaji"), get(m, "title", "english"), get(m, "title", "native"))
	titles = append(titles, nonEmptyTitles(asArr(get(m, "synonyms"))...)...)
	c := &Cand{Titles: titles, Year: yearNum(get(m, "startDate", "year")), URL: str(get(m, "siteUrl")), URLLabel: "AniList",
		Runtime: optPositive(get(m, "duration")), Eps: optPositive(get(m, "episodes")),
		Alt:     &core.ArtAlt{English: orStr(get(m, "title", "english"), ""), Romaji: orStr(get(m, "title", "romaji"), "")},
		AniInfo: aniInfoOf(m)}
	if truthy(get(m, "coverImage")) {
		c.Poster = str(get(m, "coverImage", "large"))
	}
	return c
}
