// The lookups that add to a match: runtimes, AniList and IMDb ids, genres, rating and other names.

package artwork

import (
	"log/slog"
	"strings"
	"sync"

	"github.com/CptPakundo/MPRP/internal/core"
)

// ---- lookups that enrich a match ------------------------------------------------------

// findAniList: same title on AniList: exact name (any title or synonym) and a year within one.
func (a *Artwork) findAniList(b *core.Art) (*core.ArtAlt, error) {
	types := []core.MediaKind{core.MediaSeries, core.MediaMovie}
	if b.Type == core.MediaMovie {
		types = []core.MediaKind{core.MediaMovie, core.MediaSeries}
	}
	for _, typ := range types {
		list, err := catalogOf(core.SrcAniList).Search(a, typ, b.Name, nil)
		if err != nil {
			return nil, err
		}
		y := 0
		if b.Year != core.NA {
			y = b.Year
		}
		c := pickMatch(list, b.Name, y, typ == core.MediaMovie, PickOpts{ExactOnly: true, Earliest: true})
		if c != nil && c.Alt != nil && (c.Alt.English != "" || c.Alt.Romaji != "") {
			return c.Alt, nil
		}
	}
	return nil, nil
}

var (
	reHours = re(`(\d+)\s*h`, "i")
	reMins  = re(`(\d+)\s*m`, "i")
)

func minutesOf(v any) int {
	s := str(v) // a falsy value (nil, false, 0, NaN) prints as text without "<n>h" or "<n>m", so it gives 0
	h, m := reHours.Exec(s), reMins.Exec(s)
	if h == nil && m == nil {
		return 0
	}
	total := 0
	if h != nil {
		n, _ := core.ParseIntPrefix(h.Str(1))
		total += n * minutesPerHour
	}
	if m != nil {
		n, _ := core.ParseIntPrefix(m.Str(1))
		total += n
	}
	return total
}

// attachRuntimes: IMDb's search results carry no runtime. For same-named candidates, read it from Cinemeta.
func (a *Artwork) attachRuntimes(list []*Cand, query string, typ core.MediaKind) {
	if !a.cfg.SourceOn(core.SrcCinemeta) {
		return
	}
	group := runtimeGroup(list, query)
	if len(group) < minRuntimeGroup {
		return
	}
	var wg sync.WaitGroup
	for _, c := range group {
		wg.Add(1)
		go func(c *Cand) {
			defer wg.Done()
			a.readRuntime(c, typ)
		}(c)
	}
	wg.Wait()
}

// runtimeGroup is the candidates that carry the query's name, at most maxRuntimeGroup.
func runtimeGroup(list []*Cand, query string) []*Cand {
	want := normTitle(query)
	var group []*Cand
	for _, c := range list {
		if anyName(c, func(n string) bool {
			nn := normTitle(n)
			return nn == want || (strings.HasPrefix(nn, want) && normTitle(firstSeg(n)) == want)
		}) {
			group = append(group, c)
		}
	}
	if len(group) > maxRuntimeGroup {
		group = group[:maxRuntimeGroup]
	}
	return group
}

// readRuntime sets c's runtime from Cinemeta, asking once for each IMDb id; it runs in a goroutine of its own, so a
// panic is caught here.
func (a *Artwork) readRuntime(c *Cand, typ core.MediaKind) {
	defer func() {
		if r := recover(); r != nil {
			a.warnOnce("panic:runtime", "A cover lookup failed unexpectedly.")
		}
	}()
	id := imdbIDFrom(c.URL)
	if id == "" {
		return
	}
	a.mu.Lock()
	_, have := a.runtimes[id]
	if !have {
		a.runtimes[id] = 0
	}
	a.mu.Unlock()
	if !have {
		kind := core.MediaSeries
		if typ == core.MediaMovie {
			kind = core.MediaMovie
		}
		j, err := a.net.getJSON(a.cfg.CinemetaBase+"/meta/"+string(kind)+"/"+id+".json", reqInit{TimeoutMs: cinemetaRuntimeTimeoutMs})
		a.mu.Lock()
		if err != nil {
			delete(a.runtimes, id)
		} else {
			a.runtimes[id] = minutesOf(get(j, "meta", "runtime"))
		}
		a.mu.Unlock()
	}
	a.mu.Lock()
	rt := a.runtimes[id]
	a.mu.Unlock()
	if rt > 0 {
		c.Runtime = rt
	}
}

func cleanList(v any) []string {
	var out []string
	for _, x := range asArr(v) {
		if s, ok := x.(string); ok && core.Trim(s) != "" {
			out = append(out, core.Trim(s))
		}
	}
	return out
}

// fetchInfo: genres, rating, director from Cinemeta (keyed by IMDb id) for the second line of the presence.
func (a *Artwork) fetchInfo(typ core.MediaKind, imdb string) (*core.ArtInfo, error) {
	j, err := a.net.getJSON(a.cfg.CinemetaBase+"/meta/"+string(typ)+"/"+imdb+".json", reqInit{TimeoutMs: cinemetaInfoTimeoutMs})
	if err != nil {
		return nil, err
	}
	m := get(j, "meta")
	if !truthy(m) {
		return nil, nil
	}
	info := &core.ArtInfo{Genres: cleanList(firstTruthy(get(m, "genres"), get(m, "genre")))}
	if len(info.Genres) > maxGenres {
		info.Genres = info.Genres[:maxGenres]
	}
	rating := core.ParseFloatPrefix(str(get(m, "imdbRating")))
	if rating > 0 {
		info.Rating = jsRound(rating*ratingScale) / ratingScale
	}
	if d := cleanList(get(m, "director")); len(d) > 0 {
		info.Director = d[0]
	}
	return info, nil
}

type imdbFound struct {
	id  string
	typ core.MediaKind
}

// findImdbId: same title in IMDb's search -> its id. Catalogs spell names differently, so it tries the catalog's
// name and the file's name, and accepts an exact name, or a candidate holding every word of the file's name when
// the years agree.
func (a *Artwork) findImdbId(b *core.Art, media *core.Media) (*imdbFound, error) {
	imdb := catalogOf(core.SrcIMDb)
	if !a.cfg.SourceOn(core.SrcIMDb) || imdb == nil || imdb.Search == nil {
		return nil, nil
	}
	first := core.MediaSeries
	if b.Type == core.MediaMovie {
		first = core.MediaMovie
	}
	names := imdbNames(b, media)
	by := 0
	if b.Year != core.NA {
		by = b.Year
	}
	yearOk := func(c *Cand) bool { return by == 0 || c.Year == 0 || abs(c.Year-by) <= 1 }
	second := core.MediaMovie
	if first == core.MediaMovie {
		second = core.MediaSeries
	}
	for _, typ := range []core.MediaKind{first, second} {
		for _, q := range names {
			all, err := imdb.Search(a, typ, reDashSpace.ReplaceStr(q, " "), nil)
			if err != nil {
				return nil, err
			}
			var list []*Cand
			for _, c := range all {
				if yearOk(c) {
					list = append(list, c)
				}
			}
			c := pickMatch(list, q, by, typ == core.MediaMovie, PickOpts{ExactOnly: true})
			if c == nil && media != nil && media.Title != "" {
				c = holdsEveryWord(list, media.Title)
			}
			// IMDb found it through an alternate title: trust that when the year agrees.
			if c == nil && by != 0 && len(list) > 0 && list[0].ViaAlias && list[0].Year != 0 && abs(list[0].Year-by) <= 1 {
				c = list[0]
			}
			if c != nil && imdbIDFrom(c.URL) != "" {
				return &imdbFound{imdbIDFrom(c.URL), typ}, nil
			}
		}
	}
	return nil, nil
}

// imdbNames is the names findImdbId tries, each once: the catalog's, its other names, the file's and its variants.
func imdbNames(b *core.Art, media *core.Media) []string {
	var names []string
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			names = append(names, s)
		}
	}
	add(b.Name)
	if b.Alt != nil {
		add(b.Alt.English)
		add(b.Alt.Romaji)
	}
	if media != nil {
		add(media.Title)
		for _, v := range titleVariants(media, media.Title) {
			add(v.query)
		}
	}
	return names
}

// holdsEveryWord is the first candidate whose names hold every word of title (leaving out articles), when title has
// enough words to go by; else nil.
func holdsEveryWord(list []*Cand, title string) *Cand {
	var want []string
	for _, w := range words(title) {
		if !reArticleOf.Test(w) {
			want = append(want, w)
		}
	}
	if len(want) >= minAlternateWords {
		for _, x := range list {
			have := map[string]bool{}
			for _, n := range x.Titles {
				for _, w := range words(n) {
					have[w] = true
				}
			}
			all := true
			for _, w := range want {
				if !have[w] {
					all = false
				}
			}
			if all {
				return x
			}
		}
	}
	return nil
}

func infoSummary(inf *core.ArtInfo) string {
	var parts []string
	if len(inf.Genres) > 0 {
		parts = append(parts, strings.Join(inf.Genres, "/"))
	}
	if inf.Rating != 0 {
		parts = append(parts, "★"+numStr(inf.Rating))
	}
	if inf.Director != "" {
		parts = append(parts, inf.Director)
	}
	return strings.Join(parts, ", ")
}

func hasInfoData(i *core.ArtInfo) bool { return i != nil && (len(i.Genres) > 0 || i.Rating != 0) }

// richInfo adds genres and a rating to base, from AniList's own data or from Cinemeta through an IMDb id.
func (j *lookupJob) richInfo(base *core.Art) {
	a, media := j.a, j.media
	a.mu.Lock()
	need := j.needInfo(base)
	a.mu.Unlock()
	if !need {
		return
	}
	if base.Source == core.NameAniList && hasInfoData(base.AniInfo) {
		base.Info = base.AniInfo // AniList answered with genres and a score already: no second catalog needed
		a.log(slog.LevelInfo, `Info for "`+media.Title+`" from AniList: `+infoSummary(base.Info)+`.`)
		return
	}
	if !a.cfg.SourceOn(core.SrcCinemeta) {
		return
	}
	inf, why := j.infoFromImdb(base)
	j.saveInfo(base, inf, why)
}

// infoFromImdb asks Cinemeta for the info of base, through its IMDb id (looked up when it has none): the info, or nil
// and why there is none.
func (j *lookupJob) infoFromImdb(base *core.Art) (*core.ArtInfo, string) {
	a, media := j.a, j.media
	why := "no data"
	var found *imdbFound
	if j.infoIDOf(base) == "" {
		found, _ = a.findImdbId(base, media) // AniList/TVmaze hits carry no IMDb id
	}
	imdbID := j.infoIDOf(base)
	if imdbID == "" && found != nil {
		imdbID = found.id
	}
	if imdbID == "" {
		why = "no IMDb id found"
	}
	if found != nil {
		ids := core.ArtIDs{}
		if base.IDs != nil {
			ids = *base.IDs
		}
		ids.Imdb = found.id
		base.IDs = &ids
	}
	var inf *core.ArtInfo
	if imdbID != "" {
		typ := core.MediaSeries
		if found != nil {
			typ = found.typ
		} else if base.Type == core.MediaMovie {
			typ = core.MediaMovie
		}
		var err error
		inf, err = a.fetchInfo(typ, imdbID)
		if err != nil {
			why = err.Error()
			if why == "" {
				why = "error"
			}
			inf = nil
		}
	}
	return inf, why
}

// saveInfo puts what Cinemeta answered on base, else AniList's own data, else remembers that nothing came (why).
func (j *lookupJob) saveInfo(base *core.Art, inf *core.ArtInfo, why string) {
	a, media := j.a, j.media
	if inf != nil {
		base.Info = inf
		s := infoSummary(inf)
		if s == "" {
			s = "none"
		}
		a.log(slog.LevelInfo, `Info for "`+media.Title+`": `+s+`.`)
	} else if hasInfoData(base.AniInfo) {
		base.Info = base.AniInfo // IMDb/Cinemeta didn't answer: AniList's own data will do
		a.log(slog.LevelWarn, `No IMDb info for "`+media.Title+`" (`+why+`); using AniList's genres and score.`)
	} else {
		j.miss(j.infoKey, retryMissTTL)
		a.log(slog.LevelWarn, `No genres/rating for "`+media.Title+`" (`+why+`); will retry in 5 minutes. Set richInfo: false to hide this line.`)
	}
}

// altNames adds AniList's English and romaji names to base when it is an anime that has none yet.
func (j *lookupJob) altNames(base *core.Art) {
	a := j.a
	a.mu.Lock()
	need := j.needAlt(base)
	a.mu.Unlock()
	if !need || !a.cfg.SourceOn(core.SrcAniList) {
		return
	}
	alt, err := a.findAniList(base)
	if err != nil {
		j.miss(j.aniKey, retryMissTTL)
	} else if alt != nil {
		base.Alt = alt
		a.log(slog.LevelInfo, `AniList names for "`+base.Name+`": `+joinNonEmpty(" / ", alt.English, alt.Romaji)+`.`)
	} else {
		base.AltChecked = true // checked, no AniList entry
	}
}
