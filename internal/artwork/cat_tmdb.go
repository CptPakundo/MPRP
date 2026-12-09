// TMDB: the cover search, season posters, pinned pages and episode lists, its requests and its candidates.

package artwork

import (
	"strconv"

	"github.com/CptPakundo/MPRP/internal/core"
)

const (
	// tmdbTokenMinLen: a TMDB key longer than this is a v4 token (sent as a header), a shorter one is a v3 key.
	tmdbTokenMinLen = 40
)

const tmdbBase = "https://api.themoviedb.org/3"

// catTMDB: the official API, the best data. It needs a free key (tmdbApiKey) and is skipped without one (the key rule
// is core.Sources' Usable). Episode titles of shows whose season is known.
var catTMDB = &Catalog{
	ID: core.SrcTMDB, Label: core.NameTMDB, Types: []core.MediaKind{core.MediaMovie, core.MediaSeries},
	Search: tmdbSearch, Season: tmdbSeason, Episodes: tmdbEpisodes, page: tmdbPage, ids: tmdbIDs,
}

// tmdbGet asks TMDB for path with the query q and the API key (a v3 key goes into the query, a v4 token into a header).
func (a *Artwork) tmdbGet(path string, q params) (any, error) {
	headers := tmdbAuth(a.cfg, &q)
	return a.net.getJSON(tmdbBase+path+"?"+q.String(), reqInit{Headers: headers})
}

func tmdbAuth(cfg *core.Config, q *params) map[string]string {
	h := map[string]string{}
	if u16len(cfg.TmdbAPIKey) > tmdbTokenMinLen {
		h["Authorization"] = "Bearer " + cfg.TmdbAPIKey // v4 token
	} else {
		q.set("api_key", cfg.TmdbAPIKey)
	}
	return h
}

func posterIf(path string) string {
	if path != "" {
		return "https://image.tmdb.org/t/p/w500" + path
	}
	return ""
}

// The cover side and the episode side ask for different URLs; the replay transcripts pin both: keep them apart.

// tmdbSearch finds movies or shows by name (the cover side).
func tmdbSearch(a *Artwork, typ core.MediaKind, query string, media *core.Media) ([]*Cand, error) {
	kind := "movie"
	if typ == core.MediaSeries {
		kind = "tv"
	}
	q := params{{"query", query}}
	if kind == "movie" && truthy2(media.Year) {
		q.set("year", strconv.Itoa(media.Year))
	}
	j, err := a.tmdbGet("/search/"+kind, q)
	if err != nil {
		return nil, err
	}
	var out []*Cand
	for _, r := range asArr(get(j, "results")) {
		out = append(out, tmdbCand(r, kind))
	}
	return out, nil
}

// tmdbEpisodes is the episode list of the show's season (the episode side), found by name without a TMDB id.
func tmdbEpisodes(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error) {
	cfg, a := r.cfg, r.a
	season := ctx.seasonNo
	if ctx.split {
		season = 1
	} else if media.Season != core.NA {
		season = media.Season
	}
	if season == core.NA {
		return nil, nil
	}
	id := ids.Tmdb
	if id == "" {
		q := params{}
		headers := tmdbAuth(cfg, &q)
		q.set("query", ctx.query)
		j, err := a.net.getJSON(tmdbBase+"/search/tv?"+q.String(), reqInit{Headers: headers})
		if err != nil {
			return nil, err
		}
		var cands []*Cand
		for _, x := range asArr(get(j, "results")) {
			cands = append(cands, &Cand{Titles: nonEmptyTitles(get(x, "name"), get(x, "original_name")), Year: yearOf(get(x, "first_air_date")), ID: str(get(x, "id"))})
		}
		if c := pickMatch(cands, ctx.query, ctx.yearFor(media), false, PickOpts{ExactOnly: true}); c != nil && c.ID != "" {
			id = c.ID
		}
	}
	if id == "" {
		return nil, nil
	}
	j, err := a.tmdbGet("/tv/"+id+"/season/"+strconv.Itoa(season), nil)
	if err != nil {
		return nil, err
	}
	var out []EpItem
	for _, e := range asArr(get(j, "episodes")) {
		out = append(out, EpItem{Season: float64(season), Number: epNumF(get(e, "episode_number")), Name: str(get(e, "name"))})
	}
	return out, nil
}

// tmdbSeason is the season's name and poster.
func tmdbSeason(a *Artwork, cand *Cand, media *core.Media) (*SeasonInfo, error) {
	if media.Season == core.NA || cand.Kind != "tv" {
		return nil, nil
	}
	j, err := a.tmdbGet("/tv/"+cand.Ref+"/season/"+strconv.Itoa(media.Season), nil)
	if err != nil {
		return nil, err
	}
	s := &SeasonInfo{Name: orStr(get(j, "name"), ""), Number: media.Season}
	if truthy(get(j, "poster_path")) {
		s.Poster = posterIf(str(get(j, "poster_path")))
	}
	return s, nil
}

// tmdbPage reads a pinned TMDB page; its kind comes from the page's address.
func tmdbPage(a *Artwork, e core.Entry) (core.MediaKind, *Cand, error) {
	if e.Catalog != core.SrcTMDB {
		return "", nil, nil
	}
	kind := "movie"
	if e.Kind == core.MediaSeries {
		kind = "tv"
	}
	j, err := a.tmdbGet("/"+kind+"/"+e.ID, nil)
	if err != nil {
		return "", nil, err
	}
	if truthy(get(j, "id")) {
		return e.Kind, tmdbCand(j, kind), nil
	}
	return "", nil, nil
}

// tmdbIDs keeps a show's TMDB id, by which the episode side asks for its seasons (a movie's id is of another list).
func tmdbIDs(c *Cand, to *core.ArtIDs) {
	if c.Kind == "tv" && c.Ref != "" {
		to.Tmdb = c.Ref
	}
}

// tmdbCand reads one TMDB result; kind is "movie" or "tv".
func tmdbCand(r any, kind string) *Cand {
	c := &Cand{
		Titles:   nonEmptyTitles(get(r, "name"), get(r, "title"), get(r, "original_name"), get(r, "original_title")),
		Year:     yearOf(firstTruthy(get(r, "first_air_date"), get(r, "release_date"))),
		URL:      "https://www.themoviedb.org/" + kind + "/" + tmpl(get(r, "id")),
		URLLabel: "TMDB", Ref: str(get(r, "id")), Kind: kind,
	}
	if truthy(get(r, "poster_path")) {
		c.Poster = posterIf(str(get(r, "poster_path")))
	}
	return c
}
