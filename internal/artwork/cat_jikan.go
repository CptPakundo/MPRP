// Jikan (MyAnimeList's unofficial API): the cover search for anime and an entry's episode list.

package artwork

import (
	"strconv"

	"github.com/CptPakundo/MPRP/internal/core"
)

const (
	// jikanEpisodesPerPage is how many episodes one Jikan page holds.
	jikanEpisodesPerPage = 100
)

// catJikan: anime, a third opinion: MyAnimeList's unofficial API, rate-limited, so it goes last for covers. Its
// episode list numbers an entry's episodes 1, 2, 3... the way anime files do, so a long-running show's episode 1100 is
// simply number 1100, without seasons to count through: asked first for anime. Only asked for anime; a later season
// ("S02") is an entry of its own there, so it is left to the other sources.
var catJikan = &Catalog{
	ID: core.SrcJikan, Label: core.NameJikan, Types: []core.MediaKind{core.MediaMovie, core.MediaSeries}, Earliest: true, anime: true,
	Search: jikanSearch, Episodes: jikanEpisodes, animeFirst: true,
}

var (
	reHr  = re(`(\d+)\s*hr`, "")
	reMin = re(`(\d+)\s*min`, "")
)

// jikanYear is the year a MyAnimeList entry started: its own, else the first air date's.
func jikanYear(m any) int {
	if y := yearNum(get(m, "year")); y != 0 {
		return y
	}
	return yearNum(get(m, "aired", "prop", "from", "year"))
}

// The cover side and the episode side ask for different URLs; the replay transcripts pin both: keep them apart.

// jikanSearch finds anime by name (the cover side).
func jikanSearch(a *Artwork, typ core.MediaKind, query string, media *core.Media) ([]*Cand, error) {
	j, err := a.net.getJSON(a.cfg.JikanBase+"/anime?q="+encURI(query)+"&limit="+strconv.Itoa(animeSearchLimit), reqInit{NoRetryOnTimeout: true})
	if err != nil {
		return nil, err
	}
	var out []*Cand
	for _, m := range asArr(get(j, "data")) {
		if wrongKind(typ, get(m, "type") == "Movie") {
			continue
		}
		dur := str(firstTruthy(get(m, "duration"), ""))
		mins := 0
		if h := reHr.Exec(dur); h != nil {
			n, _ := strconv.Atoi(h.Str(1))
			mins += n * minutesPerHour
		}
		if mm := reMin.Exec(dur); mm != nil {
			n, _ := strconv.Atoi(mm.Str(1))
			mins += n
		}
		titles := nonEmptyTitles(get(m, "title"), get(m, "title_english"), get(m, "title_japanese"))
		for _, x := range asArr(get(m, "titles")) {
			titles = append(titles, nonEmptyTitles(get(x, "title"))...)
		}
		titles = append(titles, nonEmptyTitles(asArr(get(m, "title_synonyms"))...)...)
		year := jikanYear(m)
		score := num(get(m, "score"))
		info := &core.ArtInfo{Genres: []string{}}
		for _, g := range asArr(get(m, "genres")) {
			if n := get(g, "name"); truthy(n) {
				info.Genres = append(info.Genres, str(n))
			}
		}
		if len(info.Genres) > maxGenres {
			info.Genres = info.Genres[:maxGenres]
		}
		if score > 0 {
			info.Rating = jsRound(score*ratingScale) / ratingScale
		}
		c := &Cand{Titles: titles, Year: year, URL: str(get(m, "url")), URLLabel: "MyAnimeList", Runtime: mins,
			Alt: &core.ArtAlt{English: orStr(get(m, "title_english"), ""), Romaji: orStr(get(m, "title"), "")}, AniInfo: info}
		if truthy(get(m, "images", "jpg")) {
			c.Poster = str(firstTruthy(get(m, "images", "jpg", "large_image_url"), get(m, "images", "jpg", "image_url")))
		}
		out = append(out, c)
	}
	return out, nil
}

// jikanEpisodes is the episode list of a MyAnimeList entry, numbered 1, 2, 3... (the episode side).
func jikanEpisodes(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error) {
	cfg, a := r.cfg, r.a
	if !ctx.anime || media.Episode == core.NA || media.Episode < 1 {
		return nil, nil
	}
	if ctx.laterSeason(media) {
		return nil, nil
	}
	year := ctx.yearFor(media)
	key := core.Lower(plain(ctx.query)) + "|" + strconv.Itoa(year)
	r.mu.Lock()
	id, known := r.mal[key]
	r.mu.Unlock()
	if !known {
		j, err := a.net.getJSON(cfg.JikanBase+"/anime?q="+r.enc(ctx.query)+"&limit="+strconv.Itoa(animeSearchLimit), reqInit{NoRetryOnTimeout: true})
		if err != nil {
			return nil, err
		}
		var cands []*Cand
		for _, m := range asArr(get(j, "data")) {
			if get(m, "type") == "Movie" {
				continue
			}
			titles := nonEmptyTitles(get(m, "title"), get(m, "title_english"))
			for _, x := range asArr(get(m, "titles")) {
				titles = append(titles, nonEmptyTitles(get(x, "title"))...)
			}
			cands = append(cands, &Cand{Titles: titles, Year: jikanYear(m), ID: str(get(m, "mal_id"))})
		}
		if c := pickMatch(cands, ctx.query, year, false, PickOpts{ExactOnly: true}); c != nil {
			id = c.ID
		}
		r.mu.Lock()
		r.mal[key] = id
		r.mu.Unlock()
	}
	if id == "" {
		return nil, nil
	}
	page := (media.Episode-1)/jikanEpisodesPerPage + 1
	j, err := a.net.getJSON(cfg.JikanBase+"/anime/"+id+"/episodes?page="+strconv.Itoa(page), reqInit{NoRetryOnTimeout: true})
	if err != nil {
		return nil, err
	}
	season := ctx.seasonFor(media)
	var out []EpItem
	for _, e := range asArr(get(j, "data")) {
		out = append(out, EpItem{Season: float64(season), Number: epNumF(get(e, "mal_id")), Name: str(firstTruthy(get(e, "title"), "")), Entry: true})
	}
	return out, nil
}
