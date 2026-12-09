package artwork

import (
	"math"
	"slices"
	"strconv"
	"sync"

	"github.com/CptPakundo/MPRP/internal/core"
)

// Looks up the real title of the episode being watched when the filename doesn't carry one
// ("Show Name Ep03" -> "S01E03 · Episode title").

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

// Resolver finds episode titles.
type Resolver struct {
	a   *Artwork
	cfg *core.Config

	mu    sync.Mutex
	bulba map[string]*bulbaPage
	mal   map[string]string // MyAnimeList ids by search ("" = not found)
}

func newResolver(a *Artwork) *Resolver {
	return &Resolver{a: a, cfg: a.cfg, bulba: map[string]*bulbaPage{}, mal: map[string]string{}}
}

// clearCaches forgets the Bulbapedia pages and the MyAnimeList ids kept in memory.
func (r *Resolver) clearCaches() {
	r.mu.Lock()
	r.bulba = map[string]*bulbaPage{}
	r.mal = map[string]string{}
	r.mu.Unlock()
}

func (r *Resolver) enc(s string) string { return encURI(plain(s)) }

func epNumF(v any) float64 {
	if f, ok := numOK(v); ok {
		return f
	}
	return math.NaN()
}

// sources is the episode-title services in the order to try them, without those switched off in the settings. For
// anime, the one asked first for anime (MyAnimeList) comes first: it numbers episodes the way anime files do (the
// others keep their order).
func (r *Resolver) sources(anime bool) []string {
	var out []string
	for _, n := range r.cfg.EpisodeSources {
		if r.cfg.SourceOn(n) {
			out = append(out, n)
		}
	}
	if anime {
		for i, n := range out {
			if c := catalogOf(n); c != nil && c.Episodes != nil && c.animeFirst && i > 0 {
				out = append([]string{n}, append(out[:i:i], out[i+1:]...)...)
				break
			}
		}
	}
	return out
}

// isAnime tells whether the file or the show it was matched to is anime (matched on a catalog that lists only anime).
func (r *Resolver) isAnime(media *core.Media, hit *core.Art) bool {
	if media.Anime || media.AnimeHint {
		return true
	}
	if hit == nil {
		return false
	}
	if hit.Alt != nil {
		return true
	}
	c := catalogNamed(hit.Source)
	return c != nil && c.anime
}

// Find returns the episode the media names, or nil. hit is the artwork match for the show (may be nil).
func (r *Resolver) Find(media *core.Media, hit *core.Art, query string, warn func(key, msg string)) *core.ArtEpisode {
	cfg := r.cfg
	if !cfg.EpisodeTitles || media == nil || !media.IsEpisode || media.Episode == core.NA || (media.EpTitle != "" && media.EpTitleBase == "") {
		return nil
	}
	if hit != nil && hit.Type == core.MediaMovie {
		return nil
	}
	fc := newFindCtx(r, media, hit, query, warn)
	for _, pass := range findPasses {
		if ep, stop := pass(fc); stop {
			return ep
		}
	}
	return nil
}

// findCtx is what the passes of Find share: the request, the show's ids, the sources in order, and (once the third
// pass has built it) the base lookup context.
type findCtx struct {
	r     *Resolver
	media *core.Media
	hit   *core.Art
	query string
	warn  func(key, msg string)
	cfg   *core.Config
	ids   core.ArtIDs
	anime bool
	srcs  []string
	ctx   epCtx
}

func newFindCtx(r *Resolver, media *core.Media, hit *core.Art, query string, warn func(key, msg string)) *findCtx {
	var ids core.ArtIDs
	if hit != nil && hit.IDs != nil {
		ids = *hit.IDs
	}
	if hit != nil && ids.Imdb == "" {
		ids.Imdb = imdbIDFrom(hit.URL)
	}
	anime := r.isAnime(media, hit)
	srcs := r.sources(anime)
	return &findCtx{r: r, media: media, hit: hit, query: query, warn: warn, cfg: r.cfg, ids: ids, anime: anime, srcs: srcs}
}

// findPasses run in order; the first to stop decides the answer (its episode, possibly nil).
var findPasses = []func(*findCtx) (ep *core.ArtEpisode, stop bool){
	findByCode, findFranchiseCodeBlock, findSourcesInOrder, findSeasonUnderEnglishName, findShowUnderEnglishName,
}

// findByCode asks Bulbapedia by production code.
func findByCode(fc *findCtx) (*core.ArtEpisode, bool) {
	r, media, hit, ids, srcs, warn := fc.r, fc.media, fc.hit, fc.ids, fc.srcs, fc.warn
	isPokemon := func() bool { return rePokemon.Test(reNonAZ.ReplaceStr(plain(media.Title), "")) }
	if media.Code != "" && slices.Contains(srcs, core.SrcBulbapedia) {
		list, err := catalogOf(core.SrcBulbapedia).Episodes(r, media, ids, epCtx{split: hit != nil && hit.Split, seasonNo: core.NA})
		if err != nil {
			warn(core.NameBulbapedia, "Bulbapedia episode lookup failed ("+err.Error()+"); no episode title for this one.")
		} else if len(list) > 0 && usable(list[0].Name) {
			e := list[0]
			return &core.ArtEpisode{Season: int(e.Season), Number: int(e.Number), Title: e.Name, Source: core.NameBulbapedia, Absolute: false, Via: media.CodePrefix}, true
		}
		// TV catalogs number Pokémon in broadcast order, off from the production codes: a Pokémon series Bulbapedia
		// covers gets no fallback.
		if isPokemon() && noCatalogFallback[media.CodePrefix] {
			return nil, true
		}
	}
	return nil, false
}

// findFranchiseCodeBlock handles a catalog entry that is one season of a franchise the TV catalogs know by its own
// name and season numbers.
func findFranchiseCodeBlock(fc *findCtx) (*core.ArtEpisode, bool) {
	r, media, hit, query, warn, cfg, ids, srcs := fc.r, fc.media, fc.hit, fc.query, fc.warn, fc.cfg, fc.ids, fc.srcs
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
		// Asked by the TV catalogs' season numbers. The catalogs that number one entry's episodes list nothing here:
		// Kitsu is asked without its id (cleared below), MyAnimeList only for anime (fctx leaves anime unset).
		for _, name := range srcs {
			p := catalogOf(name)
			if p == nil || p.Episodes == nil || p.ByCode {
				continue
			}
			if !p.usable(cfg) {
				continue
			}
			i2 := ids
			i2.Kitsu = ""
			list, err := p.Episodes(r, cm, i2, fctx)
			if err != nil {
				warn(p.Label, p.Label+" episode lookup failed ("+err.Error()+"); trying the next source.")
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
					return &core.ArtEpisode{Season: int(pk.e.Season), Number: int(pk.e.Number), Title: core.Trim(pk.e.Name), Source: p.Label, Absolute: false, Via: fctx.query}, true
				}
			}
		}
	}
	return nil, false
}

// baseCtx is the lookup context for the show as matched.
func (fc *findCtx) baseCtx() epCtx {
	media, hit, query, anime := fc.media, fc.hit, fc.query, fc.anime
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
	return ctx
}

// try asks the sources in order for the episode under this context.
func (fc *findCtx) try(ctx epCtx) *core.ArtEpisode {
	r, media, warn, cfg, ids, srcs := fc.r, fc.media, fc.warn, fc.cfg, fc.ids, fc.srcs
	for _, name := range srcs {
		p := catalogOf(name)
		if p == nil || p.Episodes == nil || p.ByCode {
			continue
		}
		if !p.usable(cfg) {
			continue
		}
		list, err := p.Episodes(r, media, ids, ctx)
		if err != nil {
			warn(p.Label, p.Label+" episode lookup failed ("+err.Error()+"); trying the next source.")
			continue
		}
		pk := pickEpisode(list, media, pickOpts{split: ctx.split, seasonNo: ctx.seasonNo, codeBlock: ctx.codeBlock})
		if pk != nil && pk.absolute && ctx.anime && p.noAbsoluteForAnime {
			continue // no title is better than a neighbour's
		}
		if pk != nil && usable(pk.e.Name) {
			return &core.ArtEpisode{Season: intOrNA(pk.e.Season), Number: intOrNA(pk.e.Number), Title: core.Trim(pk.e.Name), Source: p.Label, Absolute: pk.absolute, Via: ctx.query}
		}
	}
	return nil
}

// findSourcesInOrder builds the base context (kept for the later passes) and asks the sources by the show's name.
func findSourcesInOrder(fc *findCtx) (*core.ArtEpisode, bool) {
	fc.ctx = fc.baseCtx()
	if ep := fc.try(fc.ctx); ep != nil {
		return ep, true
	}
	return nil, false
}

// findSeasonUnderEnglishName: a season listed under a name of its own ("Show II: Subtitle") that no episode source
// knows, whose English name is the show's with the file's season number ("Show: Subtitle Season 2"): the TV catalogs
// list it as that season of the show.
func findSeasonUnderEnglishName(fc *findCtx) (*core.ArtEpisode, bool) {
	media, hit, ctx := fc.media, fc.hit, fc.ctx
	if ctx.split && hit.Alt != nil && media.Season != core.NA {
		if base, n := seasonOfName(hit.Alt.English); base != "" && n == media.Season {
			c := ctx
			c.query, c.split, c.seasonNo = base, false, core.NA
			return fc.try(c), true
		}
	}
	return nil, false
}

// findShowUnderEnglishName: a show matched on an anime catalog is often known to the TV catalogs by another name
// (romaji in the file name, English at TVmaze): try its English name. Only for a file without a season number,
// matched to a whole show that the TV catalogs are asked about by name (no IMDb or TVmaze id). It is the last pass:
// it stops with whatever it found.
func findShowUnderEnglishName(fc *findCtx) (*core.ArtEpisode, bool) {
	media, hit, ids, ctx := fc.media, fc.hit, fc.ids, fc.ctx
	if hit == nil || hit.Alt == nil || ids.Imdb != "" || ids.Tvmaze != "" || ctx.split || media.Season != core.NA {
		return nil, true
	}
	if en := hit.Alt.English; en != "" && core.Lower(plain(en)) != core.Lower(plain(ctx.query)) {
		c := ctx
		c.query = en
		return fc.try(c), true
	}
	return nil, true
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
