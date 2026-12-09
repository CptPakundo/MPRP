// TVmaze: the cover search, season names and posters, pinned pages, episode lists, and its candidates.

package artwork

import "github.com/CptPakundo/MPRP/internal/core"

const (
	// tvmazeLateMs is how long a TVmaze search is waited for in the background after its timeout (it answers a
	// new query only after 30 to 60 s).
	tvmazeLateMs = 90000
)

// catTVmaze: worldwide TV (including non-English shows), keyless. Its episode lists cover most TV (and plenty of
// anime); specials have no number and are skipped.
var catTVmaze = &Catalog{
	ID: core.SrcTVmaze, Label: core.NameTVmaze, Types: []core.MediaKind{core.MediaSeries},
	Search: tvmazeSearch, Season: tvmazeSeason, Episodes: tvmazeEpisodes, page: tvmazePage, ids: tvmazeIDs,
}

// The cover side and the episode side ask for different URLs; the replay transcripts pin both: keep them apart.

// tvmazeSearch finds shows by name (the cover side).
func tvmazeSearch(a *Artwork, typ core.MediaKind, query string, media *core.Media) ([]*Cand, error) {
	j, err := a.net.getJSON(a.cfg.TvmazeBase+"/search/shows?q="+encURI(plain(query)), reqInit{LateMs: tvmazeLateMs})
	if err != nil {
		return nil, err
	}
	var out []*Cand
	for _, r := range asArr(j) {
		s := get(r, "show")
		if !truthy(s) {
			continue
		}
		out = append(out, tvmazeCand(s))
	}
	return out, nil
}

// tvmazeEpisodes is the show's episode list (the episode side), found by IMDb id or by name without a TVmaze id.
func tvmazeEpisodes(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error) {
	cfg, a := r.cfg, r.a
	id := ids.Tvmaze
	if id == "" && ids.Imdb != "" {
		j, err := a.net.getJSON(cfg.TvmazeBase+"/lookup/shows?imdb="+ids.Imdb, reqInit{})
		if err != nil {
			return nil, err
		}
		if truthy(get(j, "id")) {
			id = str(get(j, "id"))
		}
	}
	if id == "" {
		arr, err := a.net.getJSON(cfg.TvmazeBase+"/search/shows?q="+r.enc(ctx.query), reqInit{LateMs: tvmazeLateMs})
		if err != nil {
			return nil, err
		}
		var cands []*Cand
		for _, x := range asArr(arr) {
			s := get(x, "show")
			if truthy(s) {
				cands = append(cands, &Cand{Titles: nonEmptyTitles(get(s, "name")), Year: yearOf(get(s, "premiered")), ID: str(get(s, "id"))})
			}
		}
		if c := pickMatch(cands, ctx.query, ctx.yearFor(media), false, PickOpts{ExactOnly: true}); c != nil {
			id = c.ID
		}
	}
	if id == "" {
		return nil, nil
	}
	eps, err := a.net.getJSON(cfg.TvmazeBase+"/shows/"+id+"/episodes", reqInit{})
	if err != nil {
		return nil, err
	}
	var out []EpItem
	for _, e := range asArr(eps) {
		if !truthy(e) || get(e, "number") == nil {
			continue
		}
		s, ok := numOK(get(e, "season"))
		if !ok || s < 1 {
			continue
		}
		if t := get(e, "type"); truthy(t) && t != "regular" {
			continue
		}
		out = append(out, EpItem{Season: s, Number: epNumF(get(e, "number")), Name: str(get(e, "name"))})
	}
	return out, nil
}

// tvmazeSeason is the season's name and poster, by number or by production code.
// Lists every season of the show with its own name and poster (e.g. a show whose season 14 is named "Black & White").
func tvmazeSeason(a *Artwork, cand *Cand, media *core.Media) (*SeasonInfo, error) {
	j, err := a.net.getJSON(a.cfg.TvmazeBase+"/shows/"+cand.Ref+"/seasons", reqInit{})
	if err != nil {
		return nil, err
	}
	list := asArr(j)
	var found any
	if media.Season != core.NA {
		for _, x := range list {
			if f, ok := numOK(get(x, "number")); ok && truthy(x) && int(f) == media.Season && f == float64(int(f)) {
				found = x
				break
			}
		}
	}
	if found == nil && media.CodePrefix != "" {
		found = matchSeasonByCode(list, media.CodePrefix)
	}
	if found == nil {
		return nil, nil
	}
	s := &SeasonInfo{Name: orStr(get(found, "name"), ""), Number: core.NA}
	if f, ok := numOK(get(found, "number")); ok {
		s.Number = int(f)
	}
	if truthy(get(found, "image")) {
		s.Poster = orStr(get(found, "image", "medium"), str(get(found, "image", "original")))
	}
	return s, nil
}

// tvmazePage reads a pinned TVmaze page, or an IMDb page of a show TVmaze knows by its IMDb id.
func tvmazePage(a *Artwork, e core.Entry) (core.MediaKind, *Cand, error) {
	var u string
	switch e.Catalog {
	case core.SrcTVmaze:
		u = a.cfg.TvmazeBase + "/shows/" + e.ID
	case core.SrcIMDb:
		u = a.cfg.TvmazeBase + "/lookup/shows?imdb=" + e.ID
	default:
		return "", nil, nil
	}
	j, err := a.net.getJSON(u, reqInit{})
	if err != nil {
		return "", nil, err
	}
	if truthy(get(j, "name")) {
		return core.MediaSeries, tvmazeCand(j), nil
	}
	return "", nil, nil
}

// tvmazeIDs keeps the show's TVmaze id, by which the episode side asks for its episodes.
func tvmazeIDs(c *Cand, to *core.ArtIDs) {
	if c.Ref != "" {
		to.Tvmaze = c.Ref
	}
}

// tvmazeCand reads one TVmaze show.
func tvmazeCand(s any) *Cand {
	c := &Cand{Titles: nonEmptyTitles(get(s, "name")), Year: yearOf(get(s, "premiered")), Ref: str(get(s, "id")), ID: str(get(s, "id"))}
	if truthy(get(s, "image")) {
		c.Poster = orStr(get(s, "image", "medium"), str(get(s, "image", "original")))
	}
	if u := imdbURL(str(get(s, "externals", "imdb"))); u != "" {
		c.URL, c.URLLabel = u, "IMDb"
	} else {
		c.URL, c.URLLabel = str(get(s, "url")), "TVmaze"
	}
	return c
}
