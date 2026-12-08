// Asking the catalogs at once: the order they are asked in, the answers and the explanation's notes.

package artwork

import (
	"slices"
	"strconv"
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
)

// ---- helpers --------------------------------------------------------------------------

func (a *Artwork) providerOrder(media *core.Media) []*Provider {
	cfg := a.cfg
	var order []string
	for _, n := range cfg.ArtworkSources {
		if a.provs[n] != nil && cfg.SourceOn(n) {
			order = append(order, n)
		}
	}
	if media.Anime { // fansub-style filenames: anime databases first, in priority order
		src := cfg.AnimeSources
		if src == nil {
			src = []string{core.SrcAniList}
		}
		var group []string
		for _, n := range src {
			if slices.Contains(order, n) {
				group = append(group, n)
			}
		}
		rest := []string{}
		for _, n := range order {
			if !slices.Contains(group, n) {
				rest = append(rest, n)
			}
		}
		order = append(group, rest...)
	}
	var out []*Provider
	for _, n := range order {
		p := a.provs[n]
		if p.Enabled == nil || p.Enabled(cfg) {
			out = append(out, p)
		}
	}
	return out
}

type provResult struct {
	p     *Provider
	typ   string
	names []string
	cands []*Cand
	cand  *Cand
	hit   *core.Art
}

type future struct {
	done chan struct{}
	v    *provResult
}

// async runs f on its own goroutine. A panic in f must not take the app down: it gives an empty result.
func (a *Artwork) async(f func() *provResult) *future {
	fu := &future{done: make(chan struct{})}
	go func() {
		defer close(fu.done)
		defer func() {
			if r := recover(); r != nil {
				fu.v = &provResult{}
				a.warnOnce("panic:provider", "A cover lookup failed unexpectedly.")
			}
		}()
		fu.v = f()
	}()
	return fu
}

func (f *future) wait() *provResult { <-f.done; return f.v }

func (a *Artwork) idsOf(p *Provider, c *Cand) *core.ArtIDs {
	ids := &core.ArtIDs{}
	if im := imdbIDFrom(c.URL); im != "" {
		ids.Imdb = im
	}
	if p.Label == core.NameTVmaze && c.Ref != "" {
		ids.Tvmaze = c.Ref
	}
	if p.Label == core.NameTMDB && c.Kind == "tv" && c.Ref != "" {
		ids.Tmdb = c.Ref
	}
	if p.Label == core.NameKitsu && c.Ref != "" {
		ids.Kitsu = c.Ref
	}
	return ids
}

func (a *Artwork) hitOf(p *Provider, typ string, c *Cand) *core.Art {
	art := core.NewArt()
	art.Poster, art.URL, art.URLLabel = c.Poster, c.URL, c.URLLabel
	if len(c.Titles) > 0 {
		art.Name = c.Titles[0]
	}
	if c.Year != 0 {
		art.Year = c.Year
	}
	art.Type, art.Source = typ, p.Label
	art.IDs = a.idsOf(p, c)
	art.Alt = c.Alt
	art.AniInfo = c.AniInfo
	art.ViaRank = c.ViaRank
	return art
}

func (a *Artwork) runProvider(p *Provider, typ, query string, media *core.Media, contain []string) *provResult {
	all, err := p.Search(a, typ, query, media)
	if err != nil {
		if unavailable(err) {
			a.unavail.Add(1)
		}
		a.warnOnce(p.Label, p.Label+" lookup failed ("+err.Error()+"); skipping it.")
		return &provResult{p: p, typ: typ}
	}
	var names []string
	var usable []*Cand
	for _, c := range all {
		if len(c.Titles) > 0 && c.Titles[0] != "" {
			names = append(names, c.Titles[0])
		}
		if c.Poster != "" && u16len(c.Poster) <= maxPosterLen {
			usable = append(usable, c)
		}
	}
	if p.Ranked && media.Year0() == 0 && media.DurationMin >= minRuntimeLookupMin {
		a.attachRuntimes(usable, query, typ)
	}
	c := pickMatch(usable, query, media.Year0(), typ == "movie", PickOpts{Earliest: p.Earliest, ExactOnly: p.ExactOnly, TrustAlias: p.TrustAlias, Ranked: p.Ranked, Runtime: media.DurationMin, Contain: contain})
	r := &provResult{p: p, typ: typ, names: names, cands: usable, cand: c}
	if c != nil {
		r.hit = a.hitOf(p, typ, c)
	}
	return r
}

func describe(h *core.Art) string {
	s := h.Name
	if h.Year != core.NA && h.Year != 0 {
		s += " (" + strconv.Itoa(h.Year) + ")"
	}
	if h.SeasonName != "" {
		s += " - " + h.SeasonName
	}
	return s + " via " + h.Source
}

func seenOf(results []*provResult) []string {
	var out []string
	for _, r := range results {
		if len(r.names) > 0 {
			n := r.names
			if len(n) > maxSeenNames {
				n = n[:maxSeenNames]
			}
			q := make([]string, len(n))
			for i, x := range n {
				q[i] = `"` + x + `"`
			}
			out = append(out, r.p.Label+": "+strings.Join(q, ", "))
		}
	}
	return out
}

// logHit logs the artwork found for media, with the media's label (the season or code) when withLabel is set.
func (a *Artwork) logHit(media *core.Media, withLabel bool, hit *core.Art) {
	label := ""
	if withLabel {
		label = " " + media.Label
	}
	a.log("INFO", `Artwork for "`+media.Title+`"`+label+`: `+describe(hit)+`.`)
}
