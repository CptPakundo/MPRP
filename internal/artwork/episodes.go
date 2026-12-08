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

type epProvider struct {
	label  string
	byCode bool
	enable func(cfg *core.Config) bool
	list   func(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error)

	// animeFirst: asked first for anime, whatever its place in episodeSources.
	animeFirst bool
	// entryNumbered: its list numbers one catalog entry's episodes (EpItem.Entry), not a show's seasons, so it is not
	// asked for a franchise season by the TV catalogs' season numbers.
	entryNumbered bool
	// noAbsoluteForAnime: its count through a show's seasons is not trusted for anime.
	noAbsoluteForAnime bool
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

func epNumF(v any) float64 {
	if f, ok := numOK(v); ok {
		return f
	}
	return math.NaN()
}

// buildProviders is the episode-title catalogs by id; each catalog's code is in its cat_<name>.go.
func (r *Resolver) buildProviders() map[string]*epProvider {
	P := map[string]*epProvider{}

	// Official API; needs a free key. Handles shows whose season is known.
	P[core.SrcTMDB] = &epProvider{label: core.NameTMDB, enable: tmdbUsable, list: tmdbEpisodes}

	// Keyless, covers most TV (and plenty of anime). Specials have no number and are skipped.
	P[core.SrcTVmaze] = &epProvider{label: core.NameTVmaze, list: tvmazeEpisodes}

	// Production codes (AB065, CD012...) are Bulbapedia's own episode numbers.
	P[core.SrcBulbapedia] = &epProvider{label: core.NameBulbapedia, byCode: true, list: bulbapediaEpisodes}

	// Anime entries found on Kitsu: that entry's own episode list (numbering as the entry counts it).
	P[core.SrcKitsu] = &epProvider{label: core.NameKitsu, list: kitsuEpisodes, entryNumbered: true}

	// Anime: MyAnimeList's episode list for the show (through Jikan). It numbers an entry's episodes 1, 2, 3... the way
	// anime files do, so a long-running show's episode 1100 is simply number 1100, without seasons to count through:
	// asked first for anime. Only asked for anime; a later season ("S02") is an entry of its own there, so it is left
	// to the other sources.
	P[core.SrcJikan] = &epProvider{label: core.NameJikan, list: jikanEpisodes, animeFirst: true, entryNumbered: true}

	// Stremio's IMDb-keyed catalog: full episode list per IMDb id. Cinemeta (IMDb's data) files some specials of
	// long-running anime among the episodes, so counting through its seasons can land on a neighbour's title.
	P[core.SrcCinemeta] = &epProvider{label: core.NameCinemeta, list: cinemetaEpisodes, noAbsoluteForAnime: true}
	return P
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
			if p := r.provs[n]; p != nil && p.animeFirst && i > 0 {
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
	p := r.a.providerNamed(hit.Source)
	return p != nil && p.anime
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
	anime := r.isAnime(media, hit)
	srcs := r.sources(anime)
	isPokemon := func() bool { return rePokemon.Test(reNonAZ.ReplaceStr(plain(media.Title), "")) }
	if media.Code != "" && slices.Contains(srcs, core.SrcBulbapedia) {
		list, err := r.provs[core.SrcBulbapedia].list(r, media, ids, epCtx{split: hit != nil && hit.Split, seasonNo: core.NA})
		if err != nil {
			warn(core.NameBulbapedia, "Bulbapedia episode lookup failed ("+err.Error()+"); no episode title for this one.")
		} else if len(list) > 0 && usable(list[0].Name) {
			e := list[0]
			return &core.ArtEpisode{Season: int(e.Season), Number: int(e.Number), Title: e.Name, Source: core.NameBulbapedia, Absolute: false, Via: media.CodePrefix}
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
			if p == nil || p.entryNumbered || p.byCode {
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
			if pk != nil && pk.absolute && ctx.anime && p.noAbsoluteForAnime {
				continue // no title is better than a neighbour's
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
