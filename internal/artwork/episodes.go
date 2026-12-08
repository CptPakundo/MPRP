package artwork

import (
	"math"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// Limits of the episode lookups.
const (
	// bulbaTimeout is how long a Bulbapedia page request is waited for; bulbaPageTTL is how long the Resolver keeps
	// a page it read.
	bulbaTimeout = 10 * time.Second
	bulbaPageTTL = 6 * time.Hour
	// kitsuEpisodeLimit is how many entries a Kitsu episode request asks for (the episode, and a possible twin).
	kitsuEpisodeLimit = 2
	// jikanEpisodesPerPage is how many episodes one Jikan page holds.
	jikanEpisodesPerPage = 100
)

// Looks up the real title of the episode being watched when the filename doesn't carry one
// ("Show Name Ep03" -> "S01E03 · Episode title").

var reGenericEp = re(`^(?:episode|ep\.?|folge|épisode|capítulo|capitulo)\s*#?\s*\d+(?:\.\d+)?$|^#?\d+$|^tb[ad]$`, "i")

func usable(n string) bool { return n != "" && !reGenericEp.Test(core.Trim(n)) }

// EpItem is one entry of a show's episode list.
type EpItem struct {
	Season, Number float64 // NaN = missing
	Name           string
	Entry          bool
}

type pickOpts struct {
	split     bool
	seasonNo  int // NA
	codeBlock bool
}

type picked struct {
	e        EpItem
	absolute bool
}

func epSeasonIs(x EpItem, s int) bool { return x.Season == float64(s) }

// pickEpisode selects the episode `media` names from a list of regular episodes.
func pickEpisode(list []EpItem, media *core.Media, o pickOpts) *picked {
	n := media.Episode
	if n == core.NA || len(list) == 0 {
		return nil
	}
	nf := float64(n)
	if o.codeBlock && media.Season != core.NA {
		count := func(sn int) int {
			c := 0
			for _, x := range list {
				if epSeasonIs(x, sn) {
					c++
				}
			}
			return c
		}
		here := count(media.Season)
		off := 0
		for k := 0; media.Season-k >= 1; k++ {
			rel := n - off
			if rel >= 1 && rel <= here {
				for _, x := range list {
					if epSeasonIs(x, media.Season) && x.Number == float64(rel) {
						return &picked{x, false}
					}
				}
				return nil
			}
			prev := count(media.Season - k - 1)
			if prev == 0 {
				break
			}
			off += prev
		}
		return nil
	}
	var seasons []float64
	seen := map[float64]bool{}
	allEntry := true
	for _, x := range list {
		if !seen[x.Season] {
			seen[x.Season] = true
			seasons = append(seasons, x.Season)
		}
		if !x.Entry {
			allEntry = false
		}
	}
	sort.SliceStable(seasons, func(i, j int) bool { return seasons[i] < seasons[j] })
	// A catalog entry that is one season of a franchise ("<Franchise> Part 2") must not borrow a multi-season show's season 1.
	if o.split && len(seasons) > 1 && media.Season != 1 && !allEntry {
		return nil
	}
	s := o.seasonNo
	if o.split {
		s = 1
	} else if media.Season != core.NA {
		s = media.Season
	}
	if s != core.NA {
		for _, x := range list {
			if epSeasonIs(x, s) && x.Number == nf {
				return &picked{x, false}
			}
		}
		if o.split && len(seasons) == 1 {
			for _, x := range list {
				if x.Number == nf {
					return &picked{x, false}
				}
			}
		}
		return nil
	}
	if len(seasons) == 1 {
		for _, x := range list {
			if x.Number == nf {
				return &picked{x, false}
			}
		}
		return nil
	}
	// Several seasons and the filename names none: assume absolute numbering ("Show - 30").
	sorted := append([]EpItem(nil), list...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if d := a.Season - b.Season; d != 0 && !math.IsNaN(d) {
			return d < 0
		}
		d := a.Number - b.Number
		return d < 0 && !math.IsNaN(d)
	})
	if n >= 1 && n-1 < len(sorted) {
		return &picked{sorted[n-1], true}
	}
	return nil
}

// Bulbapedia's list pages: {{Episodelistbody|AB045|Episode title|<jp>|<translation>|<us date>|<jp date>}}
var bulbapediaPages = map[string]string{
	"XY": "List_of_Pokémon_the_Series:_XY_episodes",
	"BW": "List_of_Pokémon_the_Series:_Black_&_White_episodes",
}

// Series whose catalog numbering is known to differ from the production codes.
var noCatalogFallback = map[string]bool{"XY": true}

var (
	reEpBody  = re(`\{\{Episodelistbody\|([A-Z]{2,4}\d{3})\|([^\n]*)`, "g")
	reClean1  = re(`\{\{(?:tt|ruby)\|[^|}]*\|([^}]*)\}\}`, "g")
	reClean2  = re(`\{\{[a-z]+\|([^|}]*)(?:\|[^}]*)?\}\}`, "gi")
	reClean3  = re(`\[\[(?:[^|\]]*\|)?([^\]]*)\]\]`, "g")
	reClean4  = re(`<[^>]+>|'''?|\{\{|\}\}`, "g")
	reNbsp    = re(`&nbsp;`, "g")
	reWS      = re(`\s+`, "g")
	rePokemon = re(`^pok[eé]mon$`, "i")
	reNonAZ   = re(`[^A-Za-z]`, "g")
	reBang    = re(`[!?](?=[A-Z])`, "")
)

func cleanWiki(s string) string {
	s = reClean1.ReplaceStr(s, "$1")
	s = reClean2.ReplaceStr(s, "$1")
	s = reClean3.ReplaceStr(s, "$1")
	s = reClean4.ReplaceStr(s, "")
	s = reNbsp.ReplaceStr(s, " ")
	s = reWS.ReplaceStr(s, " ")
	return core.Trim(s)
}

// parseEpisodeList reads a Bulbapedia list page: production code -> English title (first wins).
func parseEpisodeList(wikitext string) map[string]string {
	out := map[string]string{}
	for _, m := range reEpBody.FindAll(wikitext) {
		rest := []rune(m.Str(2))
		depth, end := 0, len(rest)
		for i := 0; i < len(rest); i++ {
			two := ""
			if i+1 < len(rest) {
				two = string(rest[i : i+2])
			} else {
				two = string(rest[i:])
			}
			if two == "{{" || two == "[[" {
				depth++
				i++
			} else if two == "}}" || two == "]]" {
				depth--
				i++
			} else if rest[i] == '|' && depth <= 0 {
				end = i
				break
			}
		}
		title := cleanWiki(string(rest[:end]))
		if _, has := out[m.Str(1)]; title != "" && !has {
			out[m.Str(1)] = title
		}
	}
	return out
}

type epCtx struct {
	query     string
	split     bool
	seasonNo  int // NA
	codeBlock bool
	year      int  // the matched show's first year, for a file that names none (0 = unknown)
	anime     bool // the file or the match is anime
}

// yearFor is the year that tells same-named shows apart: the file's own, else the matched show's.
func (c epCtx) yearFor(media *core.Media) int {
	if y := media.Year0(); y != 0 {
		return y
	}
	return c.year
}

// seasonFor is the season the entry-numbered providers (Bulbapedia, Kitsu, MyAnimeList) report: the file's own, unless
// the entry is split off from the show, and 1 without one.
func (c epCtx) seasonFor(media *core.Media) int {
	if !c.split && media.Season != core.NA {
		return media.Season
	}
	return 1
}

// laterSeason: the file names a season after the first of an unsplit show, which those providers list under an entry
// of its own.
func (c epCtx) laterSeason(media *core.Media) bool {
	return !c.split && media.Season != core.NA && media.Season > 1
}

type epProvider struct {
	label  string
	byCode bool
	enable func(cfg *core.Config) bool
	list   func(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error)
}

type bulbaPage struct {
	until  time.Time
	titles map[string]string
}

// Resolver finds episode titles.
type Resolver struct {
	a     *Artwork
	cfg   *core.Config
	provs map[string]*epProvider

	mu    sync.Mutex
	bulba map[string]*bulbaPage
	mal   map[string]string // MyAnimeList ids by search ("" = not found)
}

func newResolver(a *Artwork) *Resolver {
	r := &Resolver{a: a, cfg: a.cfg, bulba: map[string]*bulbaPage{}, mal: map[string]string{}}
	r.provs = r.buildProviders()
	return r
}

// clearCaches forgets the Bulbapedia pages and the MyAnimeList ids kept in memory.
func (r *Resolver) clearCaches() {
	r.mu.Lock()
	r.bulba = map[string]*bulbaPage{}
	r.mal = map[string]string{}
	r.mu.Unlock()
}

func (r *Resolver) enc(s string) string { return encURI(plain(s)) }

// bulbaList is the episode list of one Bulbapedia page (production code -> title), fetched at most every six hours.
func (r *Resolver) bulbaList(page string) (*bulbaPage, error) {
	r.mu.Lock()
	pg := r.bulba[page]
	r.mu.Unlock()
	if pg != nil && !pg.until.Before(time.Now()) {
		return pg, nil
	}
	cfg := r.cfg
	headers := map[string]string{"User-Agent": userAgent, "Accept": "application/json, text/plain"}
	api := cfg.BulbapediaBase + "/w/api.php?action=query&prop=revisions&rvprop=content&rvslots=main&format=json&formatversion=2&titles=" + encURI(page)
	status, text, err := r.a.net.fetchText(api, headers, bulbaTimeout)
	if err != nil {
		return nil, err
	}
	if status < 200 || status > 299 {
		status, text, err = r.a.net.fetchText(cfg.BulbapediaBase+"/w/index.php?title="+encURI(page)+"&action=raw", headers, bulbaTimeout)
		if err != nil {
			return nil, err
		}
	}
	if status < 200 || status > 299 {
		return nil, &FetchError{Name: "Error", Msg: "HTTP " + strconv.Itoa(status), Status: status}
	}
	if j, perr := parseJSON(text); perr == nil {
		text = wikiContent(j)
	}
	titles := parseEpisodeList(text)
	if len(titles) == 0 {
		// an error page (a rate limit, a moved page) must not stand for the list for six hours
		return nil, &FetchError{Name: "Error", Msg: "no episode list on the page"}
	}
	pg = &bulbaPage{until: time.Now().Add(bulbaPageTTL), titles: titles}
	r.mu.Lock()
	r.bulba[page] = pg
	r.mu.Unlock()
	return pg, nil
}

// wikiContent is the wikitext of the first page of a MediaWiki query answer (the current or the legacy layout of the
// revision), "" when there is none.
func wikiContent(j any) string {
	pages := get(j, "query", "pages")
	var rev any
	if arr, ok := pages.([]any); ok {
		if len(arr) > 0 {
			rev = arr[0]
		}
	} else if pages != nil {
		rev = pages
	}
	var slot any
	if revs := asArr(get(rev, "revisions")); len(revs) > 0 {
		slot = revs[0]
	}
	if !truthy(slot) {
		return ""
	}
	c := ""
	if truthy(get(slot, "slots", "main")) {
		c = str(firstTruthy(get(slot, "slots", "main", "content"), get(slot, "slots", "main", "*")))
	}
	if c == "" {
		c = str(firstTruthy(get(slot, "content"), get(slot, "*")))
	}
	return c
}

func epNumF(v any) float64 {
	if f, ok := numOK(v); ok {
		return f
	}
	return math.NaN()
}

func (r *Resolver) buildProviders() map[string]*epProvider {
	P := map[string]*epProvider{}
	cfg := r.cfg
	a := r.a

	// Official API; needs a free key. Handles shows whose season is known.
	P["tmdb"] = &epProvider{label: "TMDB", enable: func(c *core.Config) bool { return c.TmdbAPIKey != "" },
		list: func(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error) {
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
		}}

	// Keyless, covers most TV (and plenty of anime). Specials have no number and are skipped.
	P["tvmaze"] = &epProvider{label: "TVmaze",
		list: func(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error) {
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
		}}

	// Production codes (AB065, CD012...) are Bulbapedia's own episode numbers.
	P["bulbapedia"] = &epProvider{label: "Bulbapedia", byCode: true,
		list: func(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error) {
			prefix := media.CodePrefix
			page := bulbapediaPages[prefix]
			if prefix == "" || page == "" || media.Code == "" || !rePokemon.Test(reNonAZ.ReplaceStr(plain(media.Title), "")) {
				return nil, nil
			}
			n := media.Episode
			if media.CodeEpisode != core.NA {
				n = media.CodeEpisode
			}
			ns := strconv.Itoa(n)
			for len(ns) < 3 {
				ns = "0" + ns
			}
			code := prefix + ns
			pg, err := r.bulbaList(page)
			if err != nil {
				return nil, err
			}
			name, ok := pg.titles[code]
			if !ok {
				return nil, nil
			}
			return []EpItem{{Season: float64(ctx.seasonFor(media)), Number: float64(media.Episode), Name: name}}, nil
		}}

	// Anime entries found on Kitsu: that entry's own episode list (numbering as the entry counts it).
	P["kitsu"] = &epProvider{label: "Kitsu",
		list: func(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error) {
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
		}}

	// Anime: MyAnimeList's episode list for the show (through Jikan). It numbers an entry's episodes 1, 2, 3... the way
	// anime files do, so a long-running show's episode 1100 is simply number 1100, without seasons to count through.
	// Only asked for anime; a later season ("S02") is an entry of its own there, so it is left to the other sources.
	P["jikan"] = &epProvider{label: "MyAnimeList",
		list: func(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error) {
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
		}}

	// Stremio's IMDb-keyed catalog: full episode list per IMDb id.
	P["cinemeta"] = &epProvider{label: "Cinemeta",
		list: func(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error) {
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
		}}
	return P
}

// sources is the episode-title services in the order to try them, without those switched off in the settings. For
// anime, MyAnimeList comes first: it numbers episodes the way anime files do (the others keep their order).
func (r *Resolver) sources(anime bool) []string {
	var out []string
	for _, n := range r.cfg.EpisodeSources {
		if r.cfg.SourceOn(n) {
			out = append(out, n)
		}
	}
	if anime {
		for i, n := range out {
			if n == "jikan" && i > 0 {
				out = append([]string{"jikan"}, append(out[:i:i], out[i+1:]...)...)
				break
			}
		}
	}
	return out
}

// isAnime tells whether the file or the show it was matched to is anime.
func isAnime(media *core.Media, hit *core.Art) bool {
	if media.Anime || media.AnimeHint {
		return true
	}
	return hit != nil && (hit.Alt != nil || hit.Source == "AniList" || hit.Source == "Kitsu" || hit.Source == "MyAnimeList")
}

// Find returns the episode the media names, or nil. hit is the artwork match for the show (may be nil).
func (r *Resolver) Find(media *core.Media, hit *core.Art, query string, warn func(key, msg string)) *core.ArtEpisode {
	cfg := r.cfg
	if !cfg.EpisodeTitles || media == nil || !media.IsEpisode || media.Episode == core.NA || (media.EpTitle != "" && media.EpTitleBase == "") {
		return nil
	}
	if hit != nil && hit.Type == "movie" {
		return nil
	}
	var ids core.ArtIDs
	if hit != nil && hit.IDs != nil {
		ids = *hit.IDs
	}
	if hit != nil && ids.Imdb == "" {
		ids.Imdb = imdbIDFrom(hit.URL)
	}
	anime := isAnime(media, hit)
	srcs := r.sources(anime)
	isPokemon := func() bool { return rePokemon.Test(reNonAZ.ReplaceStr(plain(media.Title), "")) }
	if media.Code != "" && slices.Contains(srcs, "bulbapedia") {
		list, err := r.provs["bulbapedia"].list(r, media, ids, epCtx{split: hit != nil && hit.Split, seasonNo: core.NA})
		if err != nil {
			warn("Bulbapedia", "Bulbapedia episode lookup failed ("+err.Error()+"); no episode title for this one.")
		} else if len(list) > 0 && usable(list[0].Name) {
			e := list[0]
			return &core.ArtEpisode{Season: int(e.Season), Number: int(e.Number), Title: e.Name, Source: "Bulbapedia", Absolute: false, Via: media.CodePrefix}
		}
		// TV catalogs number Pokémon in broadcast order, off from the production codes: a Pokémon series Bulbapedia
		// covers gets no fallback.
		if isPokemon() && noCatalogFallback[media.CodePrefix] {
			return nil
		}
	}
	// A catalog entry that is one season of a franchise the TV catalogs know by its own name and season numbers.
	if hit != nil && hit.Split && media.Code != "" && media.Season != core.NA {
		cm := media
		if media.CodeEpisode != core.NA {
			c2 := *media
			c2.Episode = media.CodeEpisode
			cm = &c2
		}
		q := query
		if q == "" {
			q = media.Title
		}
		fctx := epCtx{query: q, split: false, seasonNo: core.NA, codeBlock: true}
		for _, name := range srcs {
			p := r.provs[name]
			if p == nil || name == "kitsu" || name == "jikan" || p.byCode {
				continue
			}
			if p.enable != nil && !p.enable(cfg) {
				continue
			}
			i2 := ids
			i2.Kitsu = ""
			list, err := p.list(r, cm, i2, fctx)
			if err != nil {
				warn(p.label, p.label+" episode lookup failed ("+err.Error()+"); trying the next source.")
				continue
			}
			other := false
			for _, x := range list {
				if !epSeasonIs(x, media.Season) {
					other = true
				}
			}
			if other {
				if pk := pickEpisode(list, cm, pickOpts{split: fctx.split, seasonNo: fctx.seasonNo, codeBlock: true}); pk != nil && usable(pk.e.Name) {
					return &core.ArtEpisode{Season: int(pk.e.Season), Number: int(pk.e.Number), Title: core.Trim(pk.e.Name), Source: p.label, Absolute: false, Via: fctx.query}
				}
			}
		}
	}
	ctx := epCtx{query: query, seasonNo: core.NA, anime: anime}
	if ctx.query == "" {
		ctx.query = media.Title
	}
	if hit != nil && hit.Split && hit.Name != "" {
		ctx.query = hit.Name
	}
	ctx.split = hit != nil && hit.Split
	if hit != nil && hit.SeasonNo != core.NA {
		ctx.seasonNo = hit.SeasonNo
	}
	// the matched show's first year tells it apart from others of the same name (a remake, a live-action series) when
	// the file names none; a season listed under its own name has a later year than the show, so not for that
	if hit != nil && !hit.Split && hit.SeasonNo == core.NA && hit.Year != core.NA {
		ctx.year = hit.Year
	}
	try := func(ctx epCtx) *core.ArtEpisode {
		for _, name := range srcs {
			p := r.provs[name]
			if p == nil || p.byCode {
				continue
			}
			if p.enable != nil && !p.enable(cfg) {
				continue
			}
			list, err := p.list(r, media, ids, ctx)
			if err != nil {
				warn(p.label, p.label+" episode lookup failed ("+err.Error()+"); trying the next source.")
				continue
			}
			pk := pickEpisode(list, media, pickOpts{split: ctx.split, seasonNo: ctx.seasonNo, codeBlock: ctx.codeBlock})
			if pk != nil && pk.absolute && ctx.anime && name == "cinemeta" {
				// Cinemeta (IMDb's data) files some specials of long-running anime among the episodes, so counting
				// through its seasons can land on a neighbour's title: no title is better than a wrong one
				continue
			}
			if pk != nil && usable(pk.e.Name) {
				return &core.ArtEpisode{Season: intOrNA(pk.e.Season), Number: intOrNA(pk.e.Number), Title: core.Trim(pk.e.Name), Source: p.label, Absolute: pk.absolute, Via: ctx.query}
			}
		}
		return nil
	}
	if ep := try(ctx); ep != nil {
		return ep
	}
	// A season listed under a name of its own ("Show II: Subtitle") that no episode source knows, whose English name
	// is the show's with the file's season number ("Show: Subtitle Season 2"): the TV catalogs list it as that season
	// of the show.
	if ctx.split && hit.Alt != nil && media.Season != core.NA {
		if base, n := seasonOfName(hit.Alt.English); base != "" && n == media.Season {
			c := ctx
			c.query, c.split, c.seasonNo = base, false, core.NA
			return try(c)
		}
	}
	// A show matched on an anime catalog is often known to the TV catalogs by another name (romaji in the file name,
	// English at TVmaze): try its English name. Only for a file without a season number, matched to a whole show that
	// the TV catalogs are asked about by name (no IMDb or TVmaze id).
	if hit == nil || hit.Alt == nil || ids.Imdb != "" || ids.Tvmaze != "" || ctx.split || media.Season != core.NA {
		return nil
	}
	if en := hit.Alt.English; en != "" && core.Lower(plain(en)) != core.Lower(plain(ctx.query)) {
		c := ctx
		c.query = en
		return try(c)
	}
	return nil
}

var reNameSeason = re(`^(.*?)[\s:,.–-]*\b(?:season\s*(\d{1,2})|(\d{1,2})(?:st|nd|rd|th)\s+season)\s*$`, "i")

// seasonOfName splits "Show: Subtitle Season 2" (or "2nd Season") into the show's name and the season, or "", NA.
func seasonOfName(name string) (string, int) {
	m := reNameSeason.Exec(core.Trim(name))
	if m == nil || core.Trim(m.Str(1)) == "" {
		return "", core.NA
	}
	n := m.Str(2)
	if n == "" {
		n = m.Str(3)
	}
	v, _ := strconv.Atoi(n)
	return core.Trim(m.Str(1)), v
}

func intOrNA(f float64) int {
	if math.IsNaN(f) {
		return core.NA
	}
	return int(f)
}
