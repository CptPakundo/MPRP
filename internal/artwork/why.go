package artwork

import (
	"slices"
	"strconv"
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
)

// Explain says in a few lines how the catalogs answered for media, for "Why this title?" in Copy diagnostics: which
// one matched and as what, where the episode title came from, or why nothing matched. found is what Lookup returned.
func (a *Artwork) Explain(media *core.Media, found *core.Art) []string {
	if a == nil || media == nil {
		return nil
	}
	cfg := a.cfg
	if !cfg.ShowArtwork {
		return []string{"Cover lookups are off (Titles & art)."}
	}
	var out []string
	add := func(s string) { out = append(out, s) }
	nt := normTitle(media.Title)
	fx := a.FixFor(media)
	if fx != nil {
		scope := `every file read as "` + fx.Match + `"`
		if fx.File {
			scope = "only this file"
		}
		add("Fixed by you in Fix a match (" + scope + ").")
		if fx.Search != "" && fx.Entry == "" {
			add(`Searched as "` + fx.Search + `".`)
		}
	}
	if found == nil {
		return append(out, a.explainNoMatch(media, nt)...)
	}
	out = append(out, a.explainMatch(found, fx)...)
	return append(out, a.explainDetails(media, found, nt)...)
}

// explainNoMatch says why nothing matched yet: still looking, a catalog that did not answer, or no catalog had it.
func (a *Artwork) explainNoMatch(media *core.Media, nt string) []string {
	var out []string
	add := func(s string) { out = append(out, s) }
	j := a.newLookupJob(media)
	a.mu.Lock()
	missed, soft, closest := a.missed(j.key), a.soft[j.key], a.closest[nt]
	a.mu.Unlock()
	switch {
	case missed && soft:
		add("No match yet: a catalog was slow or offline, so it is asked again soon.")
	case missed:
		add("No catalog matched.")
		if len(closest) > 0 {
			add("Closest results: " + strings.Join(closest, "; ") + ".")
		}
	default:
		add("Still being looked up.")
	}
	return out
}

// explainMatch says which catalog matched and as what.
func (a *Artwork) explainMatch(found *core.Art, fx *core.MatchFix) []string {
	cfg := a.cfg
	var out []string
	add := func(s string) { out = append(out, s) }
	if found.Source == core.NameOverride {
		add("Cover pinned by you (Fix a match).")
	} else {
		m := "Matched by " + found.Source + `: "` + found.Name + `"`
		if fx != nil && isPinned(fx, found) {
			m = "Matched as you chose: " + found.Source + ` "` + found.Name + `"`
		}
		var bits []string
		if found.Year != core.NA && found.Year != 0 {
			bits = append(bits, strconv.Itoa(found.Year))
		}
		switch found.Type {
		case core.MediaMovie:
			bits = append(bits, "a movie")
		case core.MediaSeries:
			bits = append(bits, "a show")
		}
		if len(bits) > 0 {
			m += " (" + strings.Join(bits, ", ") + ")"
		}
		if found.ViaRank {
			m += ", the best known of that name (the file has no year)"
		}
		if found.SeasonName != "" {
			m += `, season "` + found.SeasonName + `"`
		}
		add(m + ".")
		if found.Alt != nil && found.Source != core.NameAniList && cfg.AnimeTitles != core.AnimeTitlesFile {
			add("Its anime names come from AniList.")
		}
	}
	return out
}

// explainDetails says where the episode title and the genres and rating came from.
func (a *Artwork) explainDetails(media *core.Media, found *core.Art, nt string) []string {
	cfg := a.cfg
	var out []string
	add := func(s string) { out = append(out, s) }
	if ep := found.Episode; ep != nil {
		m := "Episode title from " + ep.Source
		if ep.Via != "" && normTitle(ep.Via) != nt {
			m += ` (looked up as "` + ep.Via + `")`
		}
		add(m + ".")
	} else if media.IsEpisode && media.Episode != core.NA && media.EpTitle == "" && cfg.EpisodeTitles {
		add("No episode title found (yet).")
	}
	if hasInfoData(found.Info) {
		src := "Cinemeta"
		if sameInfo(found.Info, found.AniInfo) {
			src = "AniList" // richInfo copied AniList's data into Info
		}
		add("Genres and rating from " + src + ".")
	}
	return out
}

// sameInfo reports whether Info is AniList's own data: richInfo sets Info to AniInfo, and both are saved in the cover
// cache, so the match survives a restart.
func sameInfo(info, ani *core.ArtInfo) bool {
	return hasInfoData(ani) && info != nil && info.Rating == ani.Rating && info.Director == ani.Director &&
		slices.Equal(info.Genres, ani.Genres)
}
