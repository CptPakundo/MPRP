package artwork

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/jsre"
)

// Limits inside the providers' requests.
const (
	// tmdbTokenMinLen: a TMDB key longer than this is a v4 token (sent as a header), a shorter one is a v3 key.
	tmdbTokenMinLen = 40
	// anilistPerPage is how many entries one AniList search asks for.
	anilistPerPage = 25
	// animeSearchLimit is how many entries a Kitsu or Jikan anime search asks for.
	animeSearchLimit = 15
	// wikiSearchLimit is how many pages one Wikipedia search asks for; wikiThumbSize is the cover width asked for.
	wikiSearchLimit = 6
	wikiThumbSize   = 500
	// tvmazeLateMs is how long a TVmaze search is waited for in the background after its timeout (it answers a
	// new query only after 30 to 60 s).
	tvmazeLateMs = 90000
)

var (
	reTT        = re(`^tt\d+$`, "")
	reShard     = re(`^[a-z0-9]`, "")
	reHebrew    = re(`[\u0590-\u05FF]`, "")
	reWikiTitle = re(`^(.*?)\s*\(([^)]*)\)\s*$`, "")
	reWikiKind  = re(`tv|television|series|anime|film|movie|sitcom|miniseries|manga|franchise|show`, "i")
	reHr        = re(`(\d+)\s*hr`, "")
	reMin       = re(`(\d+)\s*min`, "")
	reImdbID    = re(`imdb\.com/title/(tt\d+)`, "")
)

func yearOf(v any) int {
	if !truthy(v) {
		return 0
	}
	n, ok := core.ParseIntPrefix(u16head(str(v), 4))
	if !ok {
		return 0
	}
	return n
}

func u16head(s string, n int) string { return core.U16Slice(s, 0, n) }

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

// SeasonInfo is one season of a show.
type SeasonInfo struct {
	Poster string
	Name   string
	Number int
}

// Provider is one catalog.
type Provider struct {
	Label                                   string
	Types                                   []string
	Earliest, ExactOnly, TrustAlias, Ranked bool
	Enabled                                 func(cfg *core.Config) bool
	Search                                  func(a *Artwork, typ, query string, media *core.Media) ([]*Cand, error)
	Season                                  func(a *Artwork, cand *Cand, media *core.Media) (*SeasonInfo, error)
}

func (p *Provider) handles(t string) bool {
	return slices.Contains(p.Types, t)
}

const tmdbBase = "https://api.themoviedb.org/3"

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

func nonEmptyTitles(vals ...any) []string {
	var out []string
	for _, v := range vals {
		if truthy(v) {
			out = append(out, str(v))
		}
	}
	return out
}

func optPositive(v any) int {
	if f, ok := numOK(v); ok && f > 0 {
		return int(f)
	}
	return 0
}

func yearNum(v any) int {
	if f, ok := numOK(v); ok && f != 0 {
		return int(f)
	}
	return 0
}

// jikanYear is the year a MyAnimeList entry started: its own, else the first air date's.
func jikanYear(m any) int {
	if y := yearNum(get(m, "year")); y != 0 {
		return y
	}
	return yearNum(get(m, "aired", "prop", "from", "year"))
}

// wrongKind reports a catalog entry of the other kind than the one searched for (movie against series).
func wrongKind(typ string, isMovie bool) bool { return (typ == "movie") != isMovie }

func buildProviders() map[string]*Provider {
	P := map[string]*Provider{}

	// Official API, best data. Needs a free key (tmdbApiKey); skipped without one.
	P[core.SrcTMDB] = &Provider{
		Label: core.NameTMDB, Types: []string{"movie", "series"},
		Enabled: func(cfg *core.Config) bool { return core.SourceUsable(core.SrcTMDB, cfg) },
		Search: func(a *Artwork, typ, query string, media *core.Media) ([]*Cand, error) {
			kind := "movie"
			if typ == "series" {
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
		},
		Season: func(a *Artwork, cand *Cand, media *core.Media) (*SeasonInfo, error) {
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
		},
	}

	// Stremio's keyless IMDb-id catalog.
	P[core.SrcCinemeta] = &Provider{
		Label: core.NameCinemeta, Types: []string{"movie", "series"},
		Search: func(a *Artwork, typ, query string, media *core.Media) ([]*Cand, error) {
			j, err := a.net.getJSON(a.cfg.CinemetaBase+"/catalog/"+typ+"/top/search="+encURI(plain(query))+".json", reqInit{})
			if err != nil {
				return nil, err
			}
			var out []*Cand
			for _, m := range asArr(get(j, "metas")) {
				out = append(out, cinemetaCand(m))
			}
			return out, nil
		},
	}

	// IMDb's own search-box backend (unofficial, keyless). Finds titles Cinemeta's search misses.
	P[core.SrcIMDb] = &Provider{
		Label: core.NameIMDb, Types: []string{"movie", "series"}, TrustAlias: true, Ranked: true,
		Search: func(a *Artwork, typ, query string, media *core.Media) ([]*Cand, error) {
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
			if typ == "series" {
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
		},
	}

	// Worldwide TV (including non-English shows). Keyless.
	P[core.SrcTVmaze] = &Provider{
		Label: core.NameTVmaze, Types: []string{"series"},
		Search: func(a *Artwork, typ, query string, media *core.Media) ([]*Cand, error) {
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
		},
		// Lists every season of the show with its own name and poster (e.g. a show whose season 14 is named "Black & White").
		Season: func(a *Artwork, cand *Cand, media *core.Media) (*SeasonInfo, error) {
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
		},
	}

	// Anime: matches romaji, English and native titles plus synonyms. Keyless GraphQL.
	P[core.SrcAniList] = &Provider{
		Label: core.NameAniList, Types: []string{"movie", "series"}, Earliest: true,
		Search: func(a *Artwork, typ, query string, media *core.Media) ([]*Cand, error) {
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
		},
	}

	// Anime, second opinion: Kitsu (keyless JSON:API).
	P[core.SrcKitsu] = &Provider{
		Label: core.NameKitsu, Types: []string{"movie", "series"}, Earliest: true,
		Search: func(a *Artwork, typ, query string, media *core.Media) ([]*Cand, error) {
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
		},
	}

	// Anime, third opinion: Jikan (MyAnimeList's unofficial API). Rate-limited, so it goes last.
	P[core.SrcJikan] = &Provider{
		Label: core.NameJikan, Types: []string{"movie", "series"}, Earliest: true,
		Search: func(a *Artwork, typ, query string, media *core.Media) ([]*Cand, error) {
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
					mins += n * 60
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
					info.Rating = jsRound(score*10) / 10
				}
				c := &Cand{Titles: titles, Year: year, URL: str(get(m, "url")), URLLabel: "MyAnimeList", Runtime: mins,
					Alt: &core.ArtAlt{English: orStr(get(m, "title_english"), ""), Romaji: orStr(get(m, "title"), "")}, AniInfo: info}
				if truthy(get(m, "images", "jpg")) {
					c.Poster = str(firstTruthy(get(m, "images", "jpg", "large_image_url"), get(m, "images", "jpg", "image_url")))
				}
				out = append(out, c)
			}
			return out, nil
		},
	}

	// Last resort: the article's lead image. Exact page titles only. Hebrew titles use he.wikipedia.
	P[core.SrcWikipedia] = &Provider{
		Label: core.NameWikipedia, Types: []string{"movie", "series"}, ExactOnly: true,
		Search: func(a *Artwork, typ, query string, media *core.Media) ([]*Cand, error) {
			langs := []string{"en"}
			if reHebrew.Test(query) {
				langs = []string{"he", "en"}
			}
			var out []*Cand
			for _, lang := range langs {
				u := strings.Replace(a.cfg.WikipediaBase, "{lang}", lang, 1) // first occurrence only
				u += "/w/api.php?action=query&format=json&generator=search&gsrsearch=" + encURI(query) + "&gsrlimit=" + strconv.Itoa(wikiSearchLimit) + "&prop=pageimages&piprop=thumbnail&pithumbsize=" + strconv.Itoa(wikiThumbSize)
				j, err := a.net.getJSON(u, reqInit{NoRetryOnTimeout: true})
				if err != nil {
					return nil, err
				}
				var pages []any
				if o := asObj(get(j, "query", "pages")); o != nil {
					pages = o.Values()
				}
				sort.SliceStable(pages, func(x, y int) bool { return num0(get(pages[x], "index")) < num0(get(pages[y], "index")) })
				for _, p := range pages {
					title := str(get(p, "title"))
					m := reWikiTitle.Exec(title)
					if m != nil && !reWikiKind.Test(m.Str(2)) {
						continue
					}
					first := title
					if m != nil {
						first = m.Str(1)
					}
					c := &Cand{Titles: nonEmptyTitles(get(p, "title"), first),
						URL: "https://" + lang + ".wikipedia.org/wiki/" + encURI(strings.ReplaceAll(title, " ", "_")), URLLabel: "Wikipedia"}
					if truthy(get(p, "thumbnail")) {
						c.Poster = str(get(p, "thumbnail", "source"))
					}
					out = append(out, c)
				}
			}
			return out, nil
		},
	}
	return P
}

func num0(v any) float64 {
	if truthy(v) {
		if f, ok := numOK(v); ok {
			return f
		}
	}
	return 0
}

func firstTruthy(vs ...any) any {
	for _, v := range vs {
		if truthy(v) {
			return v
		}
	}
	if len(vs) > 0 {
		return vs[len(vs)-1]
	}
	return nil
}

func truthy2(n int) bool { return n != core.NA && n != 0 }

func firstRune(s string) string {
	for _, r := range s {
		return string(r)
	}
	return ""
}
