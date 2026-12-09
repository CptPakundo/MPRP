// The catalogs: one table of the online catalogs that the cover finder and the episode titles ask, by id.

package artwork

import (
	"slices"

	"github.com/CptPakundo/MPRP/internal/core"
)

// A Catalog is one online catalog; its entry and its code are in its cat_<name>.go. What it can do is what it has: a
// nil function is a capability it lacks, and every list of catalogs (artworkSources, episodeSources, the Fix this
// match dialog) skips a catalog without the capability asked.
type Catalog struct {
	// ID is the catalog's id (core.Src*), the name the settings list it by.
	ID string
	// Label is the match name (core.Name*): Art.Source, ArtEpisode.Source, the log and the dialog. The field name is
	// kept: the engine's Fix this match search reads it.
	Label string
	// Types are the kinds Search finds ("movie", "series").
	Types []core.MediaKind
	// How pickMatch reads its candidates.
	Earliest, ExactOnly, TrustAlias, Ranked bool

	// Search finds titles and their covers (artworkSources, the dialog); nil: no cover source.
	Search func(a *Artwork, typ core.MediaKind, query string, media *core.Media) ([]*Cand, error)
	// Season finds one season of a show found by Search (its poster and name); nil: it lists no seasons.
	Season func(a *Artwork, cand *Cand, media *core.Media) (*SeasonInfo, error)
	// Episodes lists a show's episode titles (episodeSources); nil: no episode source.
	Episodes func(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error)
	// ByCode: Episodes answers by production code only, so it is asked before the others and never in their passes.
	ByCode bool

	// page reads a catalog page a fix pins, of the catalogs whose pages it knows (pageReaders); nil: it reads none.
	page pageFunc
	// ids copies the catalog's own id of a candidate into the match's ids, so the episode side can ask by it.
	ids func(c *Cand, to *core.ArtIDs)
	// anime: the catalog lists only anime, so a show matched there is anime.
	anime bool
	// standsInFor is the id of the catalog whose entries this one lists: the dialog does not ask both.
	standsInFor string
	// animeFirst: asked first for anime, whatever its place in episodeSources.
	animeFirst bool
	// noAbsoluteForAnime: its count through a show's seasons is not trusted for anime.
	noAbsoluteForAnime bool
}

// SeasonInfo is one season of a show.
type SeasonInfo struct {
	Poster string
	Name   string
	Number int
}

// catalogs is every catalog, in the order of core.Sources (TestCatalogsMatchSources). They are never asked in this
// order: the orders are settings (artworkSources, animeSources, episodeSources) or explicit lists (suggestOrder,
// pageReaders).
var catalogs = []*Catalog{catTMDB, catIMDb, catCinemeta, catTVmaze, catAniList, catKitsu, catJikan, catWikipedia, catBulbapedia}

// catalogOf is the catalog with this id, or nil for an id that names none.
func catalogOf(id string) *Catalog {
	for _, c := range catalogs {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// catalogNamed is the cover catalog whose match name (Art.Source) is name, or nil (the user's own cover, and
// Bulbapedia, which finds no covers).
func catalogNamed(name string) *Catalog {
	for _, c := range catalogs {
		if c.Search != nil && c.Label == name {
			return c
		}
	}
	return nil
}

// handles reports whether Search finds titles of kind t.
func (c *Catalog) handles(t core.MediaKind) bool {
	return slices.Contains(c.Types, t)
}

// usable reports whether the catalog can be asked with these settings (TMDB only with a key), whether or not it is
// switched off (that is cfg.SourceOn).
func (c *Catalog) usable(cfg *core.Config) bool { return core.SourceUsable(c.ID, cfg) }
