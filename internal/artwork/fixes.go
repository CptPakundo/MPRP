package artwork

import (
	"errors"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// Fix a match: the user's fixes (core.MatchFix), the catalog page a fix pins, and the searches the window's Fix this
// match dialog asks for (Suggest, Covers). Every request goes through a.net, so each host's request gap, the blocked
// hosts and the Privacy switches apply.

// fixIndex finds the fix for a playing title: a fix for the file's exact name first, then one for the read title.
type fixIndex struct {
	byFile  map[string]*core.MatchFix // lower-cased file name
	byTitle map[string]*core.MatchFix // normTitle
}

func newFixIndex(fixes []core.MatchFix) fixIndex {
	ix := fixIndex{byFile: map[string]*core.MatchFix{}, byTitle: map[string]*core.MatchFix{}}
	for i := range fixes {
		fx := &fixes[i]
		if strings.TrimSpace(fx.Match) == "" {
			continue
		}
		if fx.File {
			ix.byFile[strings.ToLower(strings.TrimSpace(fx.Match))] = fx
		} else {
			ix.byTitle[normTitle(fx.Match)] = fx
		}
	}
	return ix
}

// FixFor is the user's fix for media (its file name, set by the engine, before its read title), or nil.
func (a *Artwork) FixFor(media *core.Media) *core.MatchFix {
	if a == nil || media == nil {
		return nil
	}
	if media.File != "" {
		if fx := a.fixes.byFile[strings.ToLower(media.File)]; fx != nil {
			return fx
		}
	}
	if media.Title == "" {
		return nil
	}
	return a.fixes.byTitle[normTitle(media.Title)]
}

// Offset moves the season and episode read from the file by the offsets of the user's fix (core.ShiftMedia), so the
// catalogs are asked, and the card shows, the catalog's numbers. shifted says it did; a number that would fall below 1
// leaves media as it is, with a warning in the log.
func (a *Artwork) Offset(media *core.Media) (out *core.Media, shifted bool) {
	fx := a.FixFor(media)
	if fx == nil || (fx.SeasonOffset == 0 && fx.EpisodeOffset == 0) || !media.IsEpisode {
		return media, false
	}
	m, ok := core.ShiftMedia(media, fx.SeasonOffset, fx.EpisodeOffset)
	if !ok {
		a.warnOnce("offset:"+fx.Match, `The episode offset of the fix for "`+fx.Match+`" would give a number below 1; it is not used for this file.`)
		return media, false
	}
	return m, m != media
}

// fixKey is the part of a cache key that a fix changes: the other name searched (as before matchFixes), or the pinned
// entry. "" without either, so the keys of titles nobody fixed stay as they were.
func fixKey(fx *core.MatchFix) string {
	if fx == nil {
		return normTitle("")
	}
	if fx.Entry != "" {
		return "@" + fx.Entry
	}
	return normTitle(fx.Search)
}

// coverOK checks a fix's own image address (http or https, at most 256 characters), with a warning once otherwise.
func (a *Artwork) coverOK(fx *core.MatchFix, media *core.Media) bool {
	c := fx.Cover
	if (strings.HasPrefix(c, "http://") || strings.HasPrefix(c, "https://")) && u16len(c) <= maxPosterLen {
		return true
	}
	a.warnOnce("ov:"+normTitle(fx.Match), `The cover pinned for "`+media.Title+`" must be an http(s) image address (at most 256 characters).`)
	return false
}

// pinned is the art of the catalog page a fix pins, with a show's season poster and name when the catalog has them.
// search is true when the page could not be had (its catalog is off under Privacy, or the page is gone) and the read
// title should be searched instead; false with nil art when the catalog did not answer (asked again later).
func (a *Artwork) pinned(fx *core.MatchFix, media *core.Media) (art *core.Art, search bool) {
	e, ok := core.EntryPage(fx.Entry)
	if !ok {
		return nil, true
	}
	p, typ, c, err := a.entryCand(e)
	if err != nil && unavailable(err) {
		a.unavail.Add(1)
		a.warnOnce("pin:"+fx.Entry, `The entry pinned for "`+media.Title+`" could not be read (`+err.Error()+`); trying again later.`)
		return nil, false
	}
	if c == nil {
		a.warnOnce("pin:"+fx.Entry, `The entry pinned for "`+media.Title+`" was not found (its catalog may be off under Privacy, or the page is gone); searching the title instead.`)
		return nil, true
	}
	hit := a.hitOf(p, typ, c)
	if typ == core.MediaSeries && media.IsEpisode && media.Season != core.NA && p.Season != nil {
		if se, err := p.Season(a, c, media); err == nil && se != nil && (se.Poster != "" || !genericSeasonName(se.Name)) {
			if se.Poster != "" {
				hit.Poster = se.Poster
			}
			if !genericSeasonName(se.Name) {
				hit.SeasonName = se.Name
			}
			hit.SeasonNo = se.Number
		}
	}
	a.log(slog.LevelInfo, `Artwork for "`+media.Title+`": `+describe(hit)+` (pinned in Fix a match).`)
	return hit, false
}

// pageFunc reads a pinned catalog page e: the kind ("movie" or "series") and the candidate, or a nil candidate when
// the catalog does not have it (or does not know pages of e's catalog).
type pageFunc func(a *Artwork, e core.Entry) (typ core.MediaKind, c *Cand, err error)

// pageReaders are the catalogs that read a page of each catalog, in the order they are asked: an IMDb page is read
// from IMDb, else Cinemeta (IMDb's entries), else TVmaze (shows only, by their IMDb id).
var pageReaders = map[string][]string{
	core.SrcIMDb:    {core.SrcIMDb, core.SrcCinemeta, core.SrcTVmaze},
	core.SrcTMDB:    {core.SrcTMDB},
	core.SrcTVmaze:  {core.SrcTVmaze},
	core.SrcAniList: {core.SrcAniList},
	core.SrcKitsu:   {core.SrcKitsu},
}

// keepErr is the error to report when no catalog had a pinned page: the first, unless a later one says a service is
// unavailable, so that the page is asked for again later rather than the title searched instead.
func keepErr(kept, err error) error {
	if kept == nil || unavailable(err) {
		return err
	}
	return kept
}

// entryCand reads a pinned catalog page: the catalog that answered, the kind ("movie" or "series") and the
// candidate, or a nil candidate when no catalog that is on has it (asked in the order of pageReaders).
func (a *Artwork) entryCand(e core.Entry) (p *Catalog, typ core.MediaKind, c *Cand, err error) {
	cfg := a.cfg
	on := func(id string) bool {
		pr := catalogOf(id)
		return cfg.ShowArtwork && pr != nil && pr.Search != nil && cfg.SourceOn(id) && pr.usable(cfg)
	}
	var firstErr error
	for _, id := range pageReaders[e.Catalog] {
		if !on(id) {
			continue
		}
		p := catalogOf(id)
		if p.page == nil {
			continue
		}
		typ, c, err := p.page(a, e)
		if err != nil {
			firstErr = keepErr(firstErr, err)
		}
		if c != nil {
			return p, typ, c, nil
		}
	}
	return nil, "", nil, firstErr
}

// ---- the Fix this match dialog -------------------------------------------------------

// Suggestion is one row of the Fix this match dialog: a catalog entry the user can pin.
type Suggestion struct {
	Name    string         `json:"name"`
	Year    int            `json:"year,omitempty"`
	Kind    core.MediaKind `json:"kind"`    // "movie" or "series"
	Catalog string         `json:"catalog"` // the catalog's name, as the window shows it
	Poster  string         `json:"poster,omitempty"`
	Entry   string         `json:"entry"` // the catalog page a fix pins
}

// Cover is one of the other catalogs' covers of a pinned title.
type Cover struct {
	URL     string `json:"url"`
	Catalog string `json:"catalog"`
}

type suggestEntry struct {
	at     time.Time
	list   []Suggestion
	covers []Cover
}

// suggestTTL is how long the dialog's answers are kept: typing the same letters again asks nothing.
const suggestTTL = 5 * time.Minute

// maxSuggested is how many remembered answers the dialog keeps before the memory is emptied.
const maxSuggested = 100

// Limits of the dialog's searches.
const (
	// minSuggestQuery is the fewest characters of a search that asks the catalogs.
	minSuggestQuery = 2
	// maxSuggestions is how many entries one search gives; maxCovers is how many covers one search gives.
	maxSuggestions = 12
	maxCovers      = 5
	// maxSuggestPosterLen is the longest cover address (in bytes) a suggestion keeps.
	maxSuggestPosterLen = 512
)

// maxSuggestCatalogs is how many catalogs one search of the dialog asks.
const maxSuggestCatalogs = 3

// suggestOrder are the catalogs the dialog may search, in the order they are chosen (Wikipedia, Jikan and Bulbapedia
// never: they are no place to pin an entry). Cinemeta lists IMDb's entries, so it stands in for IMDb when that is off.
var suggestOrder = []string{core.SrcTMDB, core.SrcIMDb, core.SrcCinemeta, core.SrcTVmaze, core.SrcAniList, core.SrcKitsu}

// SuggestCatalogs are the catalogs the dialog's searches ask (at most three, only those on under Privacy).
func (a *Artwork) SuggestCatalogs() []*Catalog {
	cfg := a.cfg
	if !cfg.ShowArtwork {
		return nil
	}
	var out []*Catalog
	for _, id := range suggestOrder {
		p := catalogOf(id)
		if p == nil || p.Search == nil || !cfg.SourceOn(id) || !p.usable(cfg) {
			continue
		}
		if p.standsInFor != "" && len(out) > 0 && out[len(out)-1] == catalogOf(p.standsInFor) {
			continue
		}
		out = append(out, p)
		if len(out) == maxSuggestCatalogs {
			break
		}
	}
	return out
}

func (a *Artwork) cached(key string) (suggestEntry, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	e, ok := a.suggested[key]
	if ok && time.Since(e.at) < suggestTTL {
		return e, true
	}
	return suggestEntry{}, false
}

func (a *Artwork) keep(key string, e suggestEntry) {
	e.at = time.Now()
	a.mu.Lock()
	if len(a.suggested) >= maxSuggested {
		clear(a.suggested)
	}
	a.suggested[key] = e
	a.mu.Unlock()
}

// suggestJob is one catalog's search of one kind of title, for Suggest.
type suggestJob struct {
	p    *Catalog
	typ  core.MediaKind
	list []*Cand
	err  error
}

// Suggest searches the dialog's catalogs for query and gives the entries found, closest names first, each once. An
// empty list with no error: nothing found, or every catalog is off.
func (a *Artwork) Suggest(query string) ([]Suggestion, error) {
	query = core.Trim(query)
	if u16len(query) < minSuggestQuery {
		return nil, nil
	}
	key := "s|" + strings.ToLower(query)
	if e, ok := a.cached(key); ok {
		return e.list, nil
	}
	var jobs []*suggestJob
	for _, p := range a.SuggestCatalogs() {
		for _, typ := range []core.MediaKind{core.MediaSeries, core.MediaMovie} {
			if p.handles(typ) {
				jobs = append(jobs, &suggestJob{p: p, typ: typ})
			}
		}
	}
	media := &core.Media{Title: query, Year: core.NA, Season: core.NA, Episode: core.NA, Index: core.NA, CodeEpisode: core.NA, BadgeEpisode: core.NA}
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					j.err = errors.New("the answer could not be read")
				}
			}()
			j.list, j.err = j.p.Search(a, j.typ, query, media)
		}()
	}
	wg.Wait()
	out, failed := suggestionsOf(jobs)
	rankSuggestions(out, query)
	if len(out) > maxSuggestions {
		out = out[:maxSuggestions]
	}
	if len(out) == 0 && failed != nil {
		return nil, failed
	}
	a.keep(key, suggestEntry{list: out})
	return out, nil
}

// suggestionsOf is the entries of the catalogs' lists, round robin over the lists so that each one's best answers come
// first, each page once; and the first error of a catalog that failed.
func suggestionsOf(jobs []*suggestJob) ([]Suggestion, error) {
	var out []Suggestion
	seen := map[string]bool{}
	var failed error
	for i := 0; ; i++ {
		more := false
		for _, j := range jobs {
			if j.err != nil {
				if failed == nil {
					failed = j.err
				}
				continue
			}
			if i >= len(j.list) {
				continue
			}
			more = true
			c := j.list[i]
			e, ok := core.EntryPage(c.URL)
			if !ok || len(c.Titles) == 0 || seen[c.URL] {
				continue
			}
			seen[c.URL] = true
			// the catalog whose page it is (TVmaze lists a show by its IMDb page when it knows it)
			s := Suggestion{Name: c.Titles[0], Year: c.Year, Kind: j.typ, Catalog: entryLabel(e.Catalog), Entry: c.URL}
			if len(c.Poster) <= maxSuggestPosterLen {
				s.Poster = c.Poster
			}
			out = append(out, s)
		}
		if !more {
			break
		}
	}
	return out, failed
}

// rankSuggestions puts the exact names of query first, then those that start with it (the order of the rest kept).
func rankSuggestions(out []Suggestion, query string) {
	nq := normTitle(query)
	rank := func(s Suggestion) int {
		n := normTitle(s.Name)
		switch {
		case n == nq:
			return 0
		case strings.HasPrefix(n, nq):
			return 1
		}
		return 2
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
}

// Covers finds the covers of one title in the other catalogs that are on (not except, the catalog of the pinned
// entry): one search each, at most five covers, each once.
func (a *Artwork) Covers(name string, year int, kind core.MediaKind, except string) []Cover {
	name = core.Trim(name)
	if name == "" || (kind != core.MediaMovie && kind != core.MediaSeries) || !a.cfg.ShowArtwork {
		return nil
	}
	key := "c|" + strings.ToLower(name) + "|" + strconv.Itoa(year) + "|" + string(kind) + "|" + except
	if e, ok := a.cached(key); ok {
		return e.covers
	}
	cfg := a.cfg
	type job struct {
		p    *Catalog
		list []*Cand
	}
	var jobs []*job
	for _, id := range suggestOrder {
		p := catalogOf(id)
		if p == nil || p.Search == nil || p.Label == except || !p.handles(kind) || !cfg.SourceOn(id) || !p.usable(cfg) {
			continue
		}
		jobs = append(jobs, &job{p: p})
	}
	y := core.NA
	if year > 0 {
		y = year
	}
	media := &core.Media{Title: name, Year: y, Season: core.NA, Episode: core.NA, Index: core.NA, CodeEpisode: core.NA, BadgeEpisode: core.NA}
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { _ = recover() }()
			j.list, _ = j.p.Search(a, kind, name, media)
		}()
	}
	wg.Wait()
	var out []Cover
	seen := map[string]bool{}
	for _, j := range jobs {
		var usable []*Cand
		for _, c := range j.list {
			if c.Poster != "" && u16len(c.Poster) <= maxPosterLen {
				usable = append(usable, c)
			}
		}
		c := pickMatch(usable, name, year, kind == core.MediaMovie, PickOpts{Earliest: j.p.Earliest, ExactOnly: j.p.ExactOnly, TrustAlias: j.p.TrustAlias})
		if c == nil || seen[c.Poster] {
			continue
		}
		seen[c.Poster] = true
		out = append(out, Cover{URL: c.Poster, Catalog: j.p.Label})
		if len(out) == maxCovers {
			break
		}
	}
	a.keep(key, suggestEntry{covers: out})
	return out
}

// isPinned reports whether found is the entry fx pins (and not what a search found after the pinned page failed).
func isPinned(fx *core.MatchFix, found *core.Art) bool {
	e, ok := core.EntryPage(fx.Entry)
	if !ok || found == nil || found.Source == core.NameOverride {
		return false
	}
	if strings.Contains(found.URL, e.ID) {
		return true
	}
	ids := found.IDs
	return ids != nil && (ids.Imdb == e.ID || ids.Tvmaze == e.ID || ids.Tmdb == e.ID || ids.Kitsu == e.ID)
}

// entryLabel names the catalog of a page a fix can pin (core.EntryPage), as the window shows it: its match name.
func entryLabel(id string) string {
	s, _ := core.SourceOf(id)
	return s.Name
}
