// Kitsu: the cover search for anime, pinned pages, an entry's episode list, and its candidates.

package artwork

import (
	"strconv"

	"github.com/CptPakundo/MPRP/internal/core"
)

const (
	// kitsuEpisodeLimit is how many entries a Kitsu episode request asks for (the episode, and a possible twin).
	kitsuEpisodeLimit = 2
)

// catKitsu: anime, a second opinion (keyless JSON:API). Its episode list is that of an entry found on Kitsu, numbered
// as the entry counts it.
var catKitsu = &Catalog{
	ID: core.SrcKitsu, Label: core.NameKitsu, Types: []core.MediaKind{core.MediaMovie, core.MediaSeries}, Earliest: true, anime: true,
	Search: kitsuSearch, Episodes: kitsuEpisodes, page: kitsuPage, ids: kitsuIDs,
}

// The cover side and the episode side ask for different URLs; the replay transcripts pin both: keep them apart.

// kitsuSearch finds anime by name (the cover side).
func kitsuSearch(a *Artwork, typ core.MediaKind, query string, media *core.Media) ([]*Cand, error) {
	j, err := a.net.getJSON(a.cfg.KitsuBase+"/anime?filter[text]="+encURI(query)+"&page[limit]="+strconv.Itoa(animeSearchLimit),
		reqInit{Headers: map[string]string{"Accept": "application/vnd.api+json"}, NoRetryOnTimeout: true})
	if err != nil {
		return nil, err
	}
	var out []*Cand
	for _, d := range asArr(get(j, "data")) {
		if wrongKind(typ, get(d, "attributes", "subtype") == "movie") {
			continue
		}
		out = append(out, kitsuCand(d))
	}
	return out, nil
}

// kitsuEpisodes is the episode of a Kitsu entry, numbered as the entry counts it (the episode side).
func kitsuEpisodes(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error) {
	cfg, a := r.cfg, r.a
	if ids.Kitsu == "" || media.Episode == core.NA {
		return nil, nil
	}
	if ctx.laterSeason(media) {
		return nil, nil
	}
	j, err := a.net.getJSON(cfg.KitsuBase+"/anime/"+ids.Kitsu+"/episodes?filter[number]="+strconv.Itoa(media.Episode)+"&page[limit]="+strconv.Itoa(kitsuEpisodeLimit),
		reqInit{Headers: map[string]string{"Accept": "application/vnd.api+json"}, NoRetryOnTimeout: true})
	if err != nil {
		return nil, err
	}
	season := ctx.seasonFor(media)
	var out []EpItem
	for _, d := range asArr(get(j, "data")) {
		x := get(d, "attributes")
		if get(x, "number") == nil {
			continue
		}
		t := get(x, "titles")
		raw := str(firstTruthy(get(t, "en_us"), get(t, "en"), get(x, "canonicalTitle"), get(t, "en_jp"), ""))
		name := raw
		if m := reBang.Exec(raw); m != nil && m.Index() > 0 {
			name = string([]rune(raw)[:m.Index()+1])
		}
		out = append(out, EpItem{Season: float64(season), Number: epNumF(get(x, "number")), Name: name, Entry: true})
	}
	return out, nil
}

// kitsuPage reads a pinned Kitsu page, whose address names the entry by its slug.
func kitsuPage(a *Artwork, e core.Entry) (core.MediaKind, *Cand, error) {
	if e.Catalog != core.SrcKitsu {
		return "", nil, nil
	}
	j, err := a.net.getJSON(a.cfg.KitsuBase+"/anime?filter[slug]="+encURI(e.ID), reqInit{Headers: map[string]string{"Accept": "application/vnd.api+json"}, NoRetryOnTimeout: true})
	if err != nil {
		return "", nil, err
	}
	if d := asArr(get(j, "data")); len(d) > 0 {
		typ := core.MediaSeries
		if get(d[0], "attributes", "subtype") == "movie" {
			typ = core.MediaMovie
		}
		return typ, kitsuCand(d[0]), nil
	}
	return "", nil, nil
}

// kitsuIDs keeps the entry's Kitsu id, by which the episode side reads that entry's own episode list.
func kitsuIDs(c *Cand, to *core.ArtIDs) {
	if c.Ref != "" {
		to.Kitsu = c.Ref
	}
}

// kitsuCand reads one Kitsu entry.
func kitsuCand(d any) *Cand {
	attrs := get(d, "attributes")
	if !truthy(attrs) {
		attrs = &OMap{M: map[string]any{}}
	}
	t := get(attrs, "titles")
	titles := nonEmptyTitles(get(attrs, "canonicalTitle"), get(t, "en"), get(t, "en_jp"), get(t, "en_us"), get(t, "ja_jp"))
	titles = append(titles, nonEmptyTitles(asArr(get(attrs, "abbreviatedTitles"))...)...)
	score := num(get(attrs, "averageRating"))
	c := &Cand{Titles: titles, Year: yearOf(get(attrs, "startDate")), Ref: str(get(d, "id")), ID: str(get(d, "id")),
		URLLabel: "Kitsu", Runtime: optPositive(get(attrs, "episodeLength")), Eps: optPositive(get(attrs, "episodeCount")),
		Alt: &core.ArtAlt{English: orStr(firstTruthy(get(t, "en"), get(t, "en_us")), ""), Romaji: orStr(firstTruthy(get(t, "en_jp"), get(attrs, "canonicalTitle")), "")}}
	if truthy(get(attrs, "posterImage")) {
		c.Poster = str(firstTruthy(get(attrs, "posterImage", "large"), get(attrs, "posterImage", "medium"), get(attrs, "posterImage", "original")))
	}
	if truthy(get(attrs, "slug")) {
		c.URL = "https://kitsu.io/anime/" + str(get(attrs, "slug"))
	}
	if score > 0 {
		c.AniInfo = &core.ArtInfo{Genres: []string{}, Rating: jsRound(score) / percentPerPoint}
	}
	return c
}
