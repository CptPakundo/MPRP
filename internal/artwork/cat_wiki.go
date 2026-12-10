// Wikipedia: the cover search, the article's lead image.

package artwork

import (
	"sort"
	"strconv"
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
)

const (
	// wikiSearchLimit is how many pages one Wikipedia search asks for; wikiThumbSize is the cover width asked for.
	wikiSearchLimit = 6
	wikiThumbSize   = 500
)

// catWikipedia: the last resort, the article's lead image. Exact page titles only; Hebrew titles use he.wikipedia.
var catWikipedia = &Catalog{
	ID: core.SrcWikipedia, Label: core.NameWikipedia, Types: []core.MediaKind{core.MediaMovie, core.MediaSeries}, ExactOnly: true,
	Search: wikiSearch,
}

var (
	reHebrew    = re(`[\u0590-\u05FF]`, "")
	reWikiTitle = re(`^(.*?)\s*\(([^)]*)\)\s*$`, "")
	reWikiKind  = re(`tv|television|series|anime|film|movie|sitcom|miniseries|manga|franchise|show`, "i")
)

// wikiSearch finds articles by exact title, on he.wikipedia too for a Hebrew title (the cover side).
func wikiSearch(a *Artwork, typ core.MediaKind, query string, media *core.Media) ([]*Cand, error) {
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
			for _, k := range o.Keys {
				pages = append(pages, o.M[k])
			}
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
}

func num0(v any) float64 {
	if truthy(v) {
		if f, ok := numOK(v); ok {
			return f
		}
	}
	return 0
}
