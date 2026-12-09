// Lookup itself: one job per file being watched, from the cache to the cover and the episode title.

package artwork

import (
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

// ---- lookup ---------------------------------------------------------------------------

// lookupJob holds what one Lookup of one title works out before it asks anything: the cache keys, the optional
// override and the predicates that decide what a cached entry still lacks.
type lookupJob struct {
	a           *Artwork
	media       *core.Media
	special     *core.Media // the title read as a show's special (core.NamedSpecial), or nil
	query       string
	overrideArt *core.Art
	fix         *core.MatchFix // the user's fix for this title or file (Fix a match), or nil
	wantEp      bool
	fullKey     string // the in-flight key: epKey when the episode title is wanted, else key
	key         string // poster/season info, per show+season
	epKey       string // the episode's own title, per episode
	infoKey     string
	aniKey      string
	lbKey       string
}

// newLookupJob works out the keys, the query and the pinned cover of one title, from the user's fix if it has one.
func (a *Artwork) newLookupJob(media *core.Media) *lookupJob {
	cfg := a.cfg
	nt := normTitle(media.Title)
	fx := a.FixFor(media)
	query := media.Title
	if fx != nil && fx.Search != "" {
		query = fx.Search
	}

	// a pinned cover without a pinned entry is the whole answer, as a pinned cover always was
	var overrideArt *core.Art
	if fx != nil && fx.Cover != "" && fx.Entry == "" && a.coverOK(fx, media) {
		overrideArt = core.NewArt()
		overrideArt.Poster, overrideArt.Name, overrideArt.Source = fx.Cover, media.Title, core.NameOverride
	}

	// Poster/season info is cached per show+season; the episode's own title per episode.
	kind := "m"
	if media.IsEpisode {
		kind = "s"
	}
	yearS, seasonS := "", ""
	if truthy2(media.Year) {
		yearS = strconv.Itoa(media.Year)
	}
	if media.Season != core.NA {
		seasonS = strconv.Itoa(media.Season)
	}
	dur := ""
	if !truthy2(media.Year) && !media.IsEpisode && media.DurationMin != 0 {
		dur = "|d" + strconv.Itoa(int(jsRound(float64(media.DurationMin)/durationBucketMin)))
	}
	key := keyVersion + kind + "|" + nt + "|" + yearS + "|" + fixKey(fx) + "|" + seasonS + "|" + media.CodePrefix + dur
	// A leading list number ("02. Show Name") is the episode number if the title turns out to be a series.
	epNo := media.Index
	if media.IsEpisode {
		epNo = media.Episode
	}
	suffix := "i"
	special := core.NamedSpecial(media)
	if media.IsEpisode {
		suffix = ""
	} else if epNo == core.NA && special != nil {
		epNo, suffix = special.Episode, "s" // used only if the show is found through the special
	}
	wantEp := cfg.EpisodeTitles && epNo != core.NA && media.EpTitle == ""
	epNoS := "null"
	if epNo != core.NA {
		epNoS = strconv.Itoa(epNo)
	}
	epKey := "ep|" + key + "|" + epNoS + suffix
	fullKey := key
	if wantEp {
		fullKey = epKey
	}
	return &lookupJob{a: a, media: media, special: special, query: query, overrideArt: overrideArt, fix: fx, wantEp: wantEp,
		fullKey: fullKey, key: key, epKey: epKey, infoKey: "info|" + key, aniKey: "ani|" + key, lbKey: "lb|" + key}
}

// inEntry is the episode's number inside the matched catalog entry; it depends on the episode, so it is worked out
// per call.
func (j *lookupJob) inEntry(b *core.Art) int {
	if b != nil && b.Split && j.media.Code != "" && j.media.Episode != core.NA {
		return j.media.Episode - b.Shift
	}
	return core.NA
}

func (j *lookupJob) merge(base *core.Art, ep *core.ArtEpisode) *core.Art {
	if base == nil && ep == nil {
		return nil
	}
	out := core.NewArt()
	if base != nil {
		*out = *base
	}
	if ep != nil {
		out.Episode = ep
	}
	if n := j.inEntry(base); n != core.NA {
		out.EpInEntry = n
	}
	if fx := j.fix; base != nil && fx != nil && fx.Cover != "" && fx.Entry != "" && j.a.coverOK(fx, j.media) {
		out.Poster = fx.Cover // the user's image over the pinned entry's cover
	}
	return out
}

// asSpecial marks a cached show as found through a named special when it is that special's show: entries cached
// before Art.Special existed get the special's name too. It never changes b itself.
func (j *lookupJob) asSpecial(b *core.Art) *core.Art {
	if b == nil || b.Special || j.special == nil || b.Type != core.MediaSeries || normTitle(b.Name) != normTitle(j.special.Title) {
		return b
	}
	cp := *b
	cp.Special = true
	return &cp
}

// fits: a cached entry only serves episodes that fall inside it (AB065 fits the first entry, AB139 needs the entry
// that continues the code).
func (j *lookupJob) fits(b *core.Art) bool {
	n := j.inEntry(b)
	return n == core.NA || (n >= 1 && (b.EntryEps == 0 || n <= b.EntryEps))
}

func (j *lookupJob) infoIDOf(b *core.Art) string {
	if b == nil || !j.a.cfg.RichInfo || b.Info != nil {
		return ""
	}
	if b.IDs != nil && b.IDs.Imdb != "" {
		return b.IDs.Imdb
	}
	return imdbIDFrom(b.URL)
}

// needInfo and needAlt say what a cached entry still lacks; the caller holds a.mu.
func (j *lookupJob) needInfo(b *core.Art) bool {
	cfg := j.a.cfg
	// richInfo can only fill it from Cinemeta, or from what AniList sent along: with neither there is nothing to wait
	// for, and the lookup must not be started again at every update for it
	possible := cfg.SourceOn(core.SrcCinemeta) || (b != nil && b.Source == core.NameAniList && hasInfoData(b.AniInfo))
	return b != nil && cfg.RichInfo && b.Info == nil && b.Source != core.NameOverride && possible && !j.a.missed(j.infoKey)
}

func (j *lookupJob) needAlt(b *core.Art) bool {
	cfg := j.a.cfg
	// the other names come from AniList (altNames): a match found there brought its own
	return b != nil && cfg.AnimeTitles != core.AnimeTitlesFile && cfg.SourceOn(core.SrcAniList) && b.Source != core.NameAniList && b.Source != core.NameOverride && b.Alt == nil && !b.AltChecked &&
		b.Info != nil && slices.Contains(b.Info.Genres, "Animation") && !j.a.missed(j.aniKey)
}

// miss remembers that key found nothing, for d.
func (j *lookupJob) miss(key string, d time.Duration) {
	j.a.mu.Lock()
	j.a.misses[key] = time.Now().Add(d)
	j.a.mu.Unlock()
}

// Lookup finds the artwork for the playing title. It waits at most artworkWaitMs for the network; if the answer
// is not there by then it returns nil and OnResolved fires when it arrives.
func (a *Artwork) Lookup(media *core.Media) *core.Art {
	cfg := a.cfg
	if !cfg.ShowArtwork || media == nil || media.Title == "" {
		return nil
	}
	// A junk name (a camera clip, a bare number such as a Blu-ray's "00062") is not looked up, unless the user fixed it
	// in Fix a match: their fix says what it is.
	if media.Junk && a.FixFor(media) == nil {
		return nil
	}
	j := a.newLookupJob(media)

	a.mu.Lock()
	if res, answered := j.cacheAnswer(); answered {
		a.mu.Unlock()
		return res
	}
	f := a.inflight[j.fullKey]
	if f == nil {
		f = &lookupFlight{done: make(chan struct{})}
		a.inflight[j.fullKey] = f
		go j.run(f)
	}
	a.mu.Unlock()

	// Don't hold up the presence for slow networks: wait briefly, then carry on and refresh the presence when the
	// lookup arrives (OnResolved).
	timer := time.NewTimer(time.Duration(cfg.ArtworkWaitMs) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-f.done:
		return f.res
	case <-timer.C:
	}
	a.mu.Lock()
	select {
	case <-f.done:
		a.mu.Unlock()
		return f.res
	default:
	}
	a.late[j.fullKey] = true
	a.mu.Unlock()
	return nil
}

// cacheAnswer is the answer the cache already has for the job: a cover, or nil for a title that found nothing, and
// true; false when the lookup has to go on. The caller holds a.mu.
func (j *lookupJob) cacheAnswer() (*core.Art, bool) {
	a := j.a
	var baseHave *core.Art
	if j.overrideArt != nil {
		baseHave = j.overrideArt
	} else if b := a.getBase(j.key); b != nil && j.fits(b) {
		baseHave = j.asSpecial(b)
	}
	epEntry, epPresent := a.getEp(j.epKey)
	if baseHave != nil && !j.needInfo(baseHave) && !j.needAlt(baseHave) && !j.needLetterboxd(baseHave) && (!j.wantEp || epPresent) {
		var ep *core.ArtEpisode
		if j.wantEp {
			ep = epEntry.ep
		}
		return j.merge(baseHave, ep), true
	}
	if baseHave == nil && a.missed(j.key) && (!j.wantEp || a.missed(j.epKey)) {
		return nil, true
	}
	return nil, false
}

// run does the lookup, publishes the result to everyone waiting on f and, when the caller had already given up,
// calls OnResolved.
func (j *lookupJob) run(f *lookupFlight) {
	a := j.a
	var result *core.Art
	func() {
		defer func() {
			if r := recover(); r != nil {
				result = nil
				a.log(slog.LevelWarn, "A cover lookup failed unexpectedly.") // no title: it could be private
			}
		}()
		result = j.body()
	}()
	a.mu.Lock()
	delete(a.inflight, j.fullKey)
	f.res = result
	close(f.done)
	cb := result != nil && a.late[j.fullKey]
	delete(a.late, j.fullKey) // whatever the outcome: the next lookup of this title starts clean
	a.mu.Unlock()
	if cb && !a.closed.Load() {
		func() {
			defer func() {
				if r := recover(); r != nil {
					a.log(slog.LevelWarn, "A cover lookup failed unexpectedly.")
				}
			}()
			a.opts.OnResolved(result)
		}()
	}
}

// body runs the lookup steps in order: the base art, the rich info, the alternative names and the Letterboxd page on
// it, the episode.
func (j *lookupJob) body() *core.Art {
	a := j.a
	base := j.baseArt()
	if base != nil && j.overrideArt == nil {
		j.richInfo(base)
		j.altNames(base)
		j.letterboxd(base)
		a.mu.Lock()
		a.put(j.key, &diskEntry{art: base})
		a.mu.Unlock()
	}
	var ep *core.ArtEpisode
	if j.wantEp {
		ep = j.episode(base)
	}
	a.save()
	return j.merge(base, ep)
}

// baseArt is the show's art: the override, the cached entry or a fresh search. Unless it is the override it is a
// private copy that body publishes again.
func (j *lookupJob) baseArt() *core.Art {
	a := j.a
	var base *core.Art
	a.mu.Lock()
	if j.overrideArt != nil {
		base = j.overrideArt
	} else if b := a.getBase(j.key); b != nil && j.fits(b) {
		cp := *j.asSpecial(b)
		base = &cp
	}
	missKey := a.missed(j.key)
	a.mu.Unlock()

	if base == nil && !missKey {
		down := a.unavail.Load()
		searchIt := true
		if j.fix != nil && j.fix.Entry != "" {
			base, searchIt = a.pinned(j.fix, j.media)
		}
		if base == nil && searchIt {
			base = a.search(j.media)
		}
		a.mu.Lock()
		if base != nil {
			a.put(j.key, &diskEntry{art: base})
		} else if a.unavail.Load() != down {
			a.softMiss(j.key) // a service was down or offline: not a real "not found"
		} else {
			a.misses[j.key] = time.Now().Add(missTTL)
			delete(a.soft, j.key)
		}
		a.mu.Unlock()
	}
	if base != nil && j.overrideArt == nil {
		cp := *base
		base = &cp // private copy; published again by body
	}
	return base
}

// episode is the episode's own title: the cached one or a fresh lookup. A source that did not answer is asked
// again sooner than one that had no such episode.
func (j *lookupJob) episode(base *core.Art) *core.ArtEpisode {
	a := j.a
	a.mu.Lock()
	cached, present := a.getEp(j.epKey)
	missEp := a.missed(j.epKey)
	a.mu.Unlock()
	if present {
		return cached.ep
	}
	if missEp {
		return nil
	}
	failed := false // a source did not answer (rather than not having the episode)
	epMedia := j.episodeMedia(base)
	var ep *core.ArtEpisode
	if epMedia != nil {
		q := j.query
		if j.fix != nil && j.fix.Entry != "" && base != nil && base.Name != "" && base.Source != core.NameOverride {
			q = base.Name // episodes are looked up as the pinned entry
		}
		ep = a.res.Find(epMedia, base, q, func(k, msg string) { failed = true; a.warnOnce(k, msg) })
	}
	j.saveEpisode(base, epMedia, ep, failed)
	if ep != nil {
		j.logEpisode(ep)
	}
	return ep
}

// episodeMedia is the media the episode is looked up for, or nil when this one has no episode to ask for.
func (j *lookupJob) episodeMedia(base *core.Art) *core.Media {
	media := j.media
	var epMedia *core.Media
	if media.IsEpisode {
		epMedia = media
		if n := j.inEntry(base); n != core.NA && n != media.Episode {
			cp := *media
			cp.Episode, cp.CodeEpisode = n, media.Episode
			epMedia = &cp
		}
	} else if base != nil && base.Type == core.MediaSeries && base.Special && j.special != nil {
		epMedia = j.special
	} else if base != nil && base.Type == core.MediaSeries && media.Index != core.NA {
		cp := *media
		cp.IsEpisode, cp.Episode = true, media.Index
		epMedia = &cp
	}
	return epMedia
}

// saveEpisode records the answer: the episode, or the miss (soon again when a source did not answer).
func (j *lookupJob) saveEpisode(base *core.Art, epMedia *core.Media, ep *core.ArtEpisode, failed bool) {
	a := j.a
	a.mu.Lock()
	if epMedia == nil && base != nil {
		a.put(j.epKey, &diskEntry{isEp: true}) // a movie: the list number is not an episode
	}
	if epMedia == nil && base == nil {
		// Nothing was found, so there is no show to ask an episode of. That holds for as long as the title's own miss:
		// without it Lookup would start a lookup again at every update ("03 - Sample.mp4" has a number, so it wants one).
		if until, ok := a.misses[j.key]; ok {
			a.misses[j.epKey] = until
		}
	}
	if ep != nil {
		a.put(j.epKey, &diskEntry{isEp: true, ep: ep})
	} else if epMedia != nil {
		if failed {
			a.softMiss(j.epKey) // a service was down or slow: ask again soon
		} else {
			a.misses[j.epKey] = time.Now().Add(missTTL)
			delete(a.soft, j.epKey)
		}
	}
	a.mu.Unlock()
}

// logEpisode writes the found episode to the log.
func (j *lookupJob) logEpisode(ep *core.ArtEpisode) {
	a, media := j.a, j.media
	num := func(n int) string {
		if n == core.NA {
			return "NaN"
		}
		return strconv.Itoa(n)
	}
	id := "S" + pad2(ep.Season) + "E" + pad2(ep.Number)
	if ep.Absolute {
		id = "#" + num(ep.Number)
	}
	via := ""
	if ep.Via != "" {
		via = ` (looked up as "` + ep.Via + `")`
	}
	a.log(slog.LevelInfo, `Episode: "`+media.Title+`" `+id+` = "`+ep.Title+`" via `+ep.Source+via+`.`)
}

func pad2(n int) string {
	if n == core.NA {
		return "NaN"
	}
	s := strconv.Itoa(n)
	if len(s) < 2 {
		s = "0" + s
	}
	return s
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}
