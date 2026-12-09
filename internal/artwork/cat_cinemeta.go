// Cinemeta (Stremio's IMDb-keyed catalog): the cover search, pinned IMDb pages, episode lists, and its candidates.

package artwork

import "github.com/CptPakundo/MPRP/internal/core"

// catCinemeta: Stremio's keyless IMDb-id catalog. It lists IMDb's entries, so the dialog asks it only when IMDb is off.
// Its episode list per IMDb id is full, but it files some specials of long-running anime among the episodes (IMDb's
// data), so counting through its seasons can land on a neighbour's title.
var catCinemeta = &Catalog{
	ID: core.SrcCinemeta, Label: core.NameCinemeta, Types: []core.MediaKind{core.MediaMovie, core.MediaSeries},
	Search: cinemetaSearch, Episodes: cinemetaEpisodes, page: cinemetaPage, standsInFor: core.SrcIMDb,
	noAbsoluteForAnime: true,
}

// The cover side and the episode side ask for different URLs; the replay transcripts pin both: keep them apart.

// cinemetaSearch finds movies or shows by name (the cover side).
func cinemetaSearch(a *Artwork, typ core.MediaKind, query string, media *core.Media) ([]*Cand, error) {
	j, err := a.net.getJSON(a.cfg.CinemetaBase+"/catalog/"+string(typ)+"/top/search="+encURI(plain(query))+".json", reqInit{})
	if err != nil {
		return nil, err
	}
	var out []*Cand
	for _, m := range asArr(get(j, "metas")) {
		out = append(out, cinemetaCand(m))
	}
	return out, nil
}

// cinemetaEpisodes is the show's full episode list by its IMDb id (the episode side), found by name without one.
func cinemetaEpisodes(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error) {
	cfg, a := r.cfg, r.a
	imdb := ids.Imdb
	if imdb == "" {
		j, err := a.net.getJSON(cfg.CinemetaBase+"/catalog/series/top/search="+r.enc(ctx.query)+".json", reqInit{})
		if err != nil {
			return nil, err
		}
		var cands []*Cand
		for _, m := range asArr(get(j, "metas")) {
			cands = append(cands, &Cand{Titles: nonEmptyTitles(get(m, "name")), Year: yearOf(get(m, "releaseInfo")), ID: str(firstTruthy(get(m, "imdb_id"), get(m, "id")))})
		}
		if c := pickMatch(cands, ctx.query, ctx.yearFor(media), false, PickOpts{ExactOnly: true}); c != nil && reTT.Test(c.ID) {
			imdb = c.ID
		}
	}
	if imdb == "" {
		return nil, nil
	}
	j, err := a.net.getJSON(cfg.CinemetaBase+"/meta/series/"+imdb+".json", reqInit{})
	if err != nil {
		return nil, err
	}
	// Cinemeta lists specials as season 0, numbered as the TV databases and media servers number them (S00E01):
	// used for a file that names season 0, never counted for one without a season
	specials := media.Season == 0
	var out []EpItem
	for _, v := range asArr(get(j, "meta", "videos")) {
		num := get(v, "episode")
		if num == nil {
			num = get(v, "number")
		}
		s, ok := numOK(get(v, "season"))
		if !ok || num == nil || s < 0 || (s == 0 && !specials) {
			continue
		}
		out = append(out, EpItem{Season: s, Number: epNumF(num), Name: str(firstTruthy(get(v, "name"), get(v, "title")))})
	}
	return out, nil
}

// cinemetaPage reads a pinned IMDb page, which Cinemeta files under its kind: asked as a show, then as a movie.
func cinemetaPage(a *Artwork, e core.Entry) (core.MediaKind, *Cand, error) {
	if e.Catalog != core.SrcIMDb {
		return "", nil, nil
	}
	var kept error
	for _, typ := range []core.MediaKind{core.MediaSeries, core.MediaMovie} {
		j, err := a.net.getJSON(a.cfg.CinemetaBase+"/meta/"+string(typ)+"/"+e.ID+".json", reqInit{})
		if err != nil {
			kept = keepErr(kept, err)
			continue
		}
		if m := get(j, "meta"); truthy(get(m, "name")) {
			return typ, cinemetaCand(m), nil
		}
	}
	return "", nil, kept
}

// cinemetaCand reads one Cinemeta meta.
func cinemetaCand(m any) *Cand {
	return &Cand{
		Titles: nonEmptyTitles(get(m, "name")), Year: yearOf(get(m, "releaseInfo")), Poster: str(get(m, "poster")),
		URL: imdbURL(str(firstTruthy(get(m, "imdb_id"), get(m, "id")))), URLLabel: "IMDb",
	}
}
