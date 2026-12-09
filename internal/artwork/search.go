// Searching the catalogs for a title: a season, one query, and all the variants of a title.

package artwork

import (
	"log/slog"
	"sort"
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
)

// searchResult is the outcome of a search: a hit, or "none" with the names seen.
type searchResult struct {
	hit  *core.Art
	seen []string
}

// seasonJob is one catalog's search of a season, started at once and read in priority order.
type seasonJob struct {
	rank int
	f    *future
}

// seasonJobs starts every catalog's search of a season, series before movies ("Third Stage" is a film), and gives
// them in priority order.
func (a *Artwork) seasonJobs(media *core.Media, query string, contain []string) []seasonJob {
	provs := a.providerOrder(media)
	var jobs []seasonJob
	for _, typ := range []core.MediaKind{core.MediaSeries, core.MediaMovie} { // movies too: "Third Stage" is a film
		for pi, p := range provs {
			if !p.handles(typ) {
				continue
			}
			p, typ := p, typ
			rank := pi * 2
			if typ != core.MediaSeries {
				rank++
			}
			jobs = append(jobs, seasonJob{rank, a.async(func() *provResult { return a.runProvider(p, typ, query, media, contain) })})
		}
	}
	sort.SliceStable(jobs, func(i, j int) bool { return jobs[i].rank < jobs[j].rank })
	return jobs
}

func (a *Artwork) searchSeason(media *core.Media, query string, contain []string) searchResult {
	jobs := a.seasonJobs(media, query, contain)
	hit, results := a.seasonAsTitle(media, query, jobs)
	if hit != nil {
		return searchResult{hit: hit}
	}
	if hit := a.seasonOfShow(media, results); hit != nil {
		return searchResult{hit: hit}
	}
	if hit := a.wholeShow(media, results); hit != nil {
		return searchResult{hit: hit}
	}
	return searchResult{seen: seenOf(results)}
}

// seasonAsTitle (a): the franchise lists its seasons as separate titles. It gives the hit, or nil and every
// catalog's answer.
func (a *Artwork) seasonAsTitle(media *core.Media, query string, jobs []seasonJob) (*core.Art, []*provResult) {
	var results []*provResult
	for _, j := range jobs {
		r := j.f.wait()
		results = append(results, r)
		m := pickSeasonEntry(r.cands, query, media.Season, media.CodePrefix)
		if m != nil {
			shift := 0
			if media.Code != "" && media.Episode != core.NA {
				if ch := chainEntry(r.cands, query, media.CodePrefix, m.Cand, media.Episode); ch != nil {
					m = &SeasonPick{Cand: ch.Cand, SeasonName: ch.SeasonName}
					shift = ch.Shift
				}
			}
			c := m.Cand
			hit := a.hitOf(r.p, r.typ, c)
			hit.ViaRank = false
			hit.SeasonName, hit.Split = m.SeasonName, true
			hit.Shift = shift
			hit.EntryEps = c.Eps
			a.logHit(media, true, hit)
			return hit, results
		}
	}
	return nil, results
}

// seasonOfShow (b): one show with numbered seasons that have their own poster and name.
func (a *Artwork) seasonOfShow(media *core.Media, results []*provResult) *core.Art {
	for _, r := range results {
		if r.typ != core.MediaSeries || r.hit == nil || r.p.Season == nil {
			continue
		}
		se, err := r.p.Season(a, r.cand, media)
		if err != nil {
			a.warnOnce(r.p.Label+":season", r.p.Label+" season lookup failed ("+err.Error()+"); using the show poster.")
			continue
		}
		if se != nil && (se.Poster != "" || !genericSeasonName(se.Name)) {
			hit := *r.hit
			if se.Poster != "" {
				hit.Poster = se.Poster
			}
			if genericSeasonName(se.Name) {
				hit.SeasonName = ""
			} else {
				hit.SeasonName = se.Name
			}
			hit.SeasonNo = se.Number
			a.logHit(media, true, &hit)
			return &hit
		}
	}
	return nil
}

// wholeShow (c): the show as a whole.
func (a *Artwork) wholeShow(media *core.Media, results []*provResult) *core.Art {
	for _, r := range results {
		if r.typ == core.MediaSeries && r.hit != nil {
			a.logHit(media, false, r.hit)
			return r.hit
		}
	}
	return nil
}

// searchTypes is the kinds of title a search asks for, in order.
func searchTypes(media *core.Media) []core.MediaKind {
	// A leading list number ("14. Show Name") points at a series episode: series first.
	types := []core.MediaKind{core.MediaMovie, core.MediaSeries}
	if media.IsEpisode {
		types = []core.MediaKind{core.MediaSeries}
	} else if media.Index != core.NA {
		types = []core.MediaKind{core.MediaSeries, core.MediaMovie}
	}
	return types
}

func (a *Artwork) searchWith(media *core.Media, query string, contain []string) searchResult {
	if media.IsEpisode && (media.Season != core.NA || media.CodePrefix != "") {
		return a.searchSeason(media, query, contain)
	}
	var seen []string
	types := searchTypes(media)
	memo := map[string]*future{}
	run := func(p *Catalog, typ core.MediaKind) *future {
		k := p.Label + "|" + string(typ)
		if memo[k] == nil {
			memo[k] = a.async(func() *provResult { return a.runProvider(p, typ, query, media, contain) })
		}
		return memo[k]
	}
	// Fansub-style (anime) files: AniList answers for every kind of title before any other catalog is consulted.
	if media.Anime && !media.IsEpisode {
		hit, aniSeen := a.aniListFirst(media, types, run)
		if hit != nil {
			return searchResult{hit: hit}
		}
		seen = append(seen, aniSeen...)
	}
	for _, typ := range types {
		var provs []*Catalog
		for _, p := range a.providerOrder(media) {
			if p.handles(typ) {
				provs = append(provs, p)
			}
		}
		jobs := make([]*future, len(provs))
		for i, p := range provs {
			jobs[i] = run(p, typ) // all start now...
		}
		if media.Year0() == 0 && !media.IsEpisode {
			if hit := a.rankedHit(media, provs, jobs); hit != nil {
				return searchResult{hit: hit}
			}
		}
		for i := range jobs { // ...best priority wins
			r := jobs[i].wait()
			if r.hit != nil {
				a.logHit(media, false, r.hit)
				return searchResult{hit: r.hit}
			}
			seen = append(seen, seenOf([]*provResult{r})...)
		}
	}
	return searchResult{seen: seen}
}

// aniListFirst asks AniList alone, for each kind of title in turn: its hit, or nil and the names it saw.
func (a *Artwork) aniListFirst(media *core.Media, types []core.MediaKind, run func(p *Catalog, typ core.MediaKind) *future) (*core.Art, []string) {
	var seen []string
	var ani *Catalog
	for _, p := range a.providerOrder(media) {
		if p.Label == core.NameAniList {
			ani = p
			break
		}
	}
	if ani != nil {
		for _, typ := range types {
			r := run(ani, typ).wait()
			if r.hit != nil {
				a.logHit(media, false, r.hit)
				return r.hit, nil
			}
			seen = append(seen, seenOf([]*provResult{r})...)
		}
	}
	return nil, seen
}

// rankedHit: no year, so a catalog that ranks by popularity can tell the well-known title from an obscure namesake.
// It gives that catalog's hit if it came through its ranking, else nil.
func (a *Artwork) rankedHit(media *core.Media, provs []*Catalog, jobs []*future) *core.Art {
	anyRanked := false
	for _, p := range provs {
		if p.Ranked {
			anyRanked = true
		}
	}
	if anyRanked {
		var all []*provResult
		for i, p := range provs {
			if p.Ranked {
				all = append(all, jobs[i].wait())
			}
		}
		for _, r := range all {
			if r.hit != nil && r.hit.ViaRank {
				a.logHit(media, false, r.hit)
				return r.hit
			}
		}
	}
	return nil
}

// searchVariants is the queries a title is searched as, in order.
func searchVariants(media *core.Media, query string) []variant {
	spaced := core.Trim(reWS.ReplaceStr(reDashSpace.ReplaceStr(query, " "), " "))
	vars := titleVariants(media, query)
	var lead, rest []variant
	for _, v := range vars {
		if v.first {
			lead = append(lead, v)
		} else {
			rest = append(rest, v)
		}
	}
	var numbered []variant
	if media.IndexTitle != "" && query == media.Title {
		numbered = []variant{{query: media.IndexTitle}}
	}
	// "Some Title 1964" (no technical tags, so the year was not split off): try it as title + year first.
	var trailYear []variant
	if media.Year0() == 0 && !media.IsEpisode {
		if ty := reYearTail.Exec(query); ty != nil && reHasLetter.Test(ty.Str(1)) {
			y, _ := core.ParseIntPrefix(ty.Str(2))
			trailYear = []variant{{query: ty.Str(1), year: y}}
		}
	}
	// "Studio's Show Name" is listed as "Show Name": the studio's possessive is a prefix.
	var stripped []variant
	if pm := reStudio.Exec(query); pm != nil {
		stripped = []variant{{query: pm.Str(1)}}
	}
	var seq []variant
	seq = append(seq, trailYear...)
	seq = append(seq, lead...)
	if spaced != query {
		seq = append(seq, variant{query: spaced})
	}
	seq = append(seq, variant{query: query})
	seq = append(seq, rest...)
	seq = append(seq, numbered...)
	seq = append(seq, stripped...)
	seq = append(seq, franchiseSubtitle(media, query)...)
	return seq
}

func (a *Artwork) search(media *core.Media) *core.Art {
	query := media.Title
	if fx := a.FixFor(media); fx != nil && fx.Search != "" {
		query = fx.Search
	}
	var seen []string
	for _, v := range searchVariants(media, query) {
		m := media
		if v.year != 0 {
			cp := *media
			cp.Year = v.year
			m = &cp
		}
		r := a.searchWith(m, v.query, v.contain)
		if r.hit != nil {
			return a.variantHit(media, v, r.hit)
		}
		seen = append(seen, r.seen...)
	}
	// "Sample Show - Special 03" or "Sample Show OVA 2", not found as a title of its own: the show's special (S00E03).
	if sp := core.NamedSpecial(media); sp != nil && query == media.Title {
		r := a.searchWith(sp, sp.Title, nil)
		if r.hit != nil && r.hit.Type == core.MediaSeries {
			h := *r.hit
			h.Special = true
			return &h
		}
		seen = append(seen, r.seen...)
	}
	a.logNoMatch(media, seen)
	return nil
}

// variantHit is the hit a variant found, named as the variant says it is.
func (a *Artwork) variantHit(media *core.Media, v variant, hit *core.Art) *core.Art {
	cfg := a.cfg
	if v.subtitle != "" && cfg.CatalogTitle {
		h := *hit
		h.Name = h.Name + ": " + v.subtitle // the catalog lists the title without it
		return &h
	}
	// a catalog that answers "Sample Show - Special 03" with the show itself found the special's show
	if sp := core.NamedSpecial(media); sp != nil && hit.Type == core.MediaSeries && normTitle(hit.Name) == normTitle(sp.Title) {
		h := *hit
		h.Special = true
		return &h
	}
	return hit
}

// logNoMatch logs that nothing matched, with the closest names seen (kept for Explain).
func (a *Artwork) logNoMatch(media *core.Media, seen []string) {
	extra := ""
	if len(seen) > 0 {
		uniq := []string{}
		have := map[string]bool{}
		for _, s := range seen {
			if !have[s] {
				have[s] = true
				uniq = append(uniq, s)
			}
		}
		if len(uniq) > maxClosestNames {
			uniq = uniq[:maxClosestNames]
		}
		extra = " Closest results - " + strings.Join(uniq, "; ") + "."
		a.mu.Lock()
		if len(a.closest) >= maxClosestTitles {
			clear(a.closest)
		}
		a.closest[normTitle(media.Title)] = uniq // for Explain
		a.mu.Unlock()
	}
	a.log(slog.LevelInfo, `No artwork match for "`+media.Title+`".`+extra+` You can fix it with "Wrong title or cover?" under the preview, or in Titles & art > Fix a match.`)
}

var (
	reYearTail  = re(`^(.*\S)\s+((?:19|20)\d{2})$`, "")
	reHasLetter = re(`\p{L}`, "u")
	reStudio    = re(`^(?:marvel|dc|disney|pixar|tom clancy|stephen king|john carpenter|clive barker|george a\.? romero|walt disney)['’]s\s+(.{4,})$`, "i")
)
