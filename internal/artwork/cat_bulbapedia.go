// Bulbapedia: the episode titles of Pokémon by production code, read from its episode list pages.

package artwork

import (
	"strconv"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/remote"
)

const (
	// bulbaTimeout is how long a Bulbapedia page request is waited for; bulbaPageTTL is how long the Resolver keeps
	// a page it read.
	bulbaTimeout = 10 * time.Second
	bulbaPageTTL = 6 * time.Hour
)

// catBulbapedia: episode titles only, by production code (AB065, CD012...: Bulbapedia's own episode numbers).
var catBulbapedia = &Catalog{
	ID: core.SrcBulbapedia, Label: core.NameBulbapedia,
	Episodes: bulbapediaEpisodes, ByCode: true,
}

type bulbaPage struct {
	until  time.Time
	titles map[string]string
}

// Bulbapedia's list pages: {{Episodelistbody|AB045|Episode title|<jp>|<translation>|<us date>|<jp date>}}
var bulbapediaPages = map[string]string{
	"XY": "List_of_Pokémon_the_Series:_XY_episodes",
	"BW": "List_of_Pokémon_the_Series:_Black_&_White_episodes",
}

// Series whose catalog numbering is known to differ from the production codes.
var noCatalogFallback = map[string]bool{"XY": true}

var (
	reEpBody  = re(`\{\{Episodelistbody\|([A-Z]{2,4}\d{3})\|([^\n]*)`, "g")
	reClean1  = re(`\{\{(?:tt|ruby)\|[^|}]*\|([^}]*)\}\}`, "g")
	reClean2  = re(`\{\{[a-z]+\|([^|}]*)(?:\|[^}]*)?\}\}`, "gi")
	reClean3  = re(`\[\[(?:[^|\]]*\|)?([^\]]*)\]\]`, "g")
	reClean4  = re(`<[^>]+>|'''?|\{\{|\}\}`, "g")
	reNbsp    = re(`&nbsp;`, "g")
	reWS      = re(`\s+`, "g")
	rePokemon = re(`^pok[eé]mon$`, "i")
	reNonAZ   = re(`[^A-Za-z]`, "g")
	// A "!" or "?" with a capital right behind it: "Go!Title" yes, "Wow!" and "Go! Title" no. The capital is only
	// looked at, not part of the match.
	reBang = re(`[!?](?=[A-Z])`, "")
)

func cleanWiki(s string) string {
	s = reClean1.ReplaceStr(s, "$1")
	s = reClean2.ReplaceStr(s, "$1")
	s = reClean3.ReplaceStr(s, "$1")
	s = reClean4.ReplaceStr(s, "")
	s = reNbsp.ReplaceStr(s, " ")
	s = reWS.ReplaceStr(s, " ")
	return core.Trim(s)
}

// parseEpisodeList reads a Bulbapedia list page: production code -> English title (first wins).
func parseEpisodeList(wikitext string) map[string]string {
	out := map[string]string{}
	for _, m := range reEpBody.FindAll(wikitext) {
		rest := []rune(m.Str(2))
		depth, end := 0, len(rest)
		for i := 0; i < len(rest); i++ {
			two := ""
			if i+1 < len(rest) {
				two = string(rest[i : i+2])
			} else {
				two = string(rest[i:])
			}
			if two == "{{" || two == "[[" {
				depth++
				i++
			} else if two == "}}" || two == "]]" {
				depth--
				i++
			} else if rest[i] == '|' && depth <= 0 {
				end = i
				break
			}
		}
		title := cleanWiki(string(rest[:end]))
		if _, has := out[m.Str(1)]; title != "" && !has {
			out[m.Str(1)] = title
		}
	}
	return out
}

// bulbaList is the episode list of one Bulbapedia page (production code -> title), fetched at most every six hours.
func (r *Resolver) bulbaList(page string) (*bulbaPage, error) {
	r.mu.Lock()
	pg := r.bulba[page]
	r.mu.Unlock()
	if pg != nil && !pg.until.Before(time.Now()) {
		return pg, nil
	}
	cfg := r.cfg
	headers := map[string]string{"User-Agent": userAgent, "Accept": "application/json, text/plain"}
	api := cfg.BulbapediaBase + "/w/api.php?action=query&prop=revisions&rvprop=content&rvslots=main&format=json&formatversion=2&titles=" + encURI(page)
	status, text, err := r.a.net.fetchText(api, headers, bulbaTimeout)
	if err != nil {
		return nil, err
	}
	if !remote.OK(status) {
		status, text, err = r.a.net.fetchText(cfg.BulbapediaBase+"/w/index.php?title="+encURI(page)+"&action=raw", headers, bulbaTimeout)
		if err != nil {
			return nil, err
		}
	}
	if !remote.OK(status) {
		return nil, &FetchError{Name: "Error", Msg: "HTTP " + strconv.Itoa(status), Status: status}
	}
	if j, perr := parseJSON(text); perr == nil {
		text = wikiContent(j)
	}
	titles := parseEpisodeList(text)
	if len(titles) == 0 {
		// an error page (a rate limit, a moved page) must not stand for the list for six hours
		return nil, &FetchError{Name: "Error", Msg: "no episode list on the page"}
	}
	pg = &bulbaPage{until: time.Now().Add(bulbaPageTTL), titles: titles}
	r.mu.Lock()
	r.bulba[page] = pg
	r.mu.Unlock()
	return pg, nil
}

// wikiContent is the wikitext of the first page of a MediaWiki query answer (the current or the legacy layout of the
// revision), "" when there is none.
func wikiContent(j any) string {
	pages := get(j, "query", "pages")
	var rev any
	if arr, ok := pages.([]any); ok {
		if len(arr) > 0 {
			rev = arr[0]
		}
	} else if pages != nil {
		rev = pages
	}
	var slot any
	if revs := asArr(get(rev, "revisions")); len(revs) > 0 {
		slot = revs[0]
	}
	if !truthy(slot) {
		return ""
	}
	c := ""
	if truthy(get(slot, "slots", "main")) {
		c = str(firstTruthy(get(slot, "slots", "main", "content"), get(slot, "slots", "main", "*")))
	}
	if c == "" {
		c = str(firstTruthy(get(slot, "content"), get(slot, "*")))
	}
	return c
}

// bulbapediaEpisodes is the title of the episode the file's production code names ("AB065"), from Bulbapedia's list.
func bulbapediaEpisodes(r *Resolver, media *core.Media, ids core.ArtIDs, ctx epCtx) ([]EpItem, error) {
	prefix := media.CodePrefix
	page := bulbapediaPages[prefix]
	if prefix == "" || page == "" || media.Code == "" || !rePokemon.Test(reNonAZ.ReplaceStr(plain(media.Title), "")) {
		return nil, nil
	}
	n := media.Episode
	if media.CodeEpisode != core.NA {
		n = media.CodeEpisode
	}
	ns := strconv.Itoa(n)
	for len(ns) < episodeNumberWidth {
		ns = "0" + ns
	}
	code := prefix + ns
	pg, err := r.bulbaList(page)
	if err != nil {
		return nil, err
	}
	name, ok := pg.titles[code]
	if !ok {
		return nil, nil
	}
	return []EpItem{{Season: float64(ctx.seasonFor(media)), Number: float64(media.Episode), Name: name}}, nil
}
