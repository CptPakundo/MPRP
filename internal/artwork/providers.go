package artwork

import (
	"slices"

	"github.com/CptPakundo/MPRP/internal/core"
)

// Limits inside the providers' requests shared by more than one catalog.
const (
	// animeSearchLimit is how many entries a Kitsu or Jikan anime search asks for.
	animeSearchLimit = 15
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

	// page reads a catalog page a fix pins, of the catalogs whose pages it knows (pageReaders); nil: it reads none.
	page pageFunc
	// ids copies the catalog's own id of a candidate into the match's ids, so the episode side can ask by it.
	ids func(c *Cand, to *core.ArtIDs)
	// anime: the catalog lists only anime, so a show matched there is anime.
	anime bool
	// standsInFor is the id of the catalog whose entries this one lists: the dialog does not ask both.
	standsInFor string
}

func (p *Provider) handles(t string) bool {
	return slices.Contains(p.Types, t)
}

// providerNamed is the catalog whose match name (Art.Source) is name, or nil (the user's own cover, Bulbapedia).
func (a *Artwork) providerNamed(name string) *Provider {
	for _, p := range a.provs {
		if p.Label == name {
			return p
		}
	}
	return nil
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

// wrongKind reports a catalog entry of the other kind than the one searched for (movie against series).
func wrongKind(typ string, isMovie bool) bool { return (typ == "movie") != isMovie }

// buildProviders is the cover search's catalogs by id; each catalog's code is in its cat_<name>.go.
func buildProviders() map[string]*Provider {
	P := map[string]*Provider{}

	// Official API, best data. Needs a free key (tmdbApiKey); skipped without one.
	P[core.SrcTMDB] = &Provider{
		Label: core.NameTMDB, Types: []string{"movie", "series"},
		Enabled: tmdbUsable, Search: tmdbSearch, Season: tmdbSeason, page: tmdbPage, ids: tmdbIDs,
	}

	// Stremio's keyless IMDb-id catalog. It lists IMDb's entries, so the dialog asks it only when IMDb is off.
	P[core.SrcCinemeta] = &Provider{
		Label: core.NameCinemeta, Types: []string{"movie", "series"},
		Search: cinemetaSearch, page: cinemetaPage, standsInFor: core.SrcIMDb,
	}

	// IMDb's own search-box backend (unofficial, keyless). Finds titles Cinemeta's search misses.
	P[core.SrcIMDb] = &Provider{
		Label: core.NameIMDb, Types: []string{"movie", "series"}, TrustAlias: true, Ranked: true,
		Search: imdbSearch, page: imdbPage,
	}

	// Worldwide TV (including non-English shows). Keyless.
	P[core.SrcTVmaze] = &Provider{
		Label: core.NameTVmaze, Types: []string{"series"},
		Search: tvmazeSearch, Season: tvmazeSeason, page: tvmazePage, ids: tvmazeIDs,
	}

	// Anime: matches romaji, English and native titles plus synonyms. Keyless GraphQL.
	P[core.SrcAniList] = &Provider{
		Label: core.NameAniList, Types: []string{"movie", "series"}, Earliest: true, anime: true,
		Search: anilistSearch, page: anilistPage,
	}

	// Anime, second opinion: Kitsu (keyless JSON:API).
	P[core.SrcKitsu] = &Provider{
		Label: core.NameKitsu, Types: []string{"movie", "series"}, Earliest: true, anime: true,
		Search: kitsuSearch, page: kitsuPage, ids: kitsuIDs,
	}

	// Anime, third opinion: Jikan (MyAnimeList's unofficial API). Rate-limited, so it goes last.
	P[core.SrcJikan] = &Provider{
		Label: core.NameJikan, Types: []string{"movie", "series"}, Earliest: true, anime: true,
		Search: jikanSearch,
	}

	// Last resort: the article's lead image. Exact page titles only. Hebrew titles use he.wikipedia.
	P[core.SrcWikipedia] = &Provider{
		Label: core.NameWikipedia, Types: []string{"movie", "series"}, ExactOnly: true,
		Search: wikiSearch,
	}
	return P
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
