// The variants of a title that are tried when it finds nothing.

package artwork

import (
	"strings"

	"github.com/CptPakundo/MPRP/internal/core"
)

// Gates of the title variants tried when a title finds nothing (a franchise tail, an indexed or subtitled name).
const (
	// minFranchiseWords and minFranchiseNameLen: the head of "<franchise> a ... story" must have this many words
	// and this many characters.
	minFranchiseWords   = 2
	minFranchiseNameLen = 6
	// minSubtitleParts is the fewest parts of "head: tail" that make a subtitle variant.
	minSubtitleParts = 2
	// minShortTailLen is the shortest tail of a dated, indexed title; minTailLen and minTailWords are the shortest
	// tail of any other title; minHeadLen is the shortest head that is asked for as well.
	minShortTailLen = 4
	minTailLen      = 8
	minTailWords    = 2
	minHeadLen      = 3
)

// ---- title variants -------------------------------------------------------------------

type variant struct {
	query    string
	contain  []string
	first    bool
	year     int
	subtitle string // added back to the catalog's title (franchiseSubtitle)
}

// reFranchiseTail: a film named "<Title>: A <Franchise> Mystery" loses its colon in a file name, and the catalogs list
// it as "<Title>" alone.
var reFranchiseTail = re(`^(.+?\S)\s+((?:a|an)\s+(?:\S+\s+){1,3}(?:mystery|story|movie|film|adventure|tale|saga|legend|odyssey))$`, "i")

// franchiseSubtitle: the last-resort search for such a film: "<Title>" alone, only with the file's year (so the
// catalog's year has to agree), and only when the title is long enough to be distinctive.
func franchiseSubtitle(media *core.Media, query string) []variant {
	if media.IsEpisode || media.Year0() == 0 {
		return nil
	}
	m := reFranchiseTail.Exec(query)
	if m == nil || len(words(m.Str(1))) < minFranchiseWords || u16len(normTitle(m.Str(1))) < minFranchiseNameLen {
		return nil
	}
	return []variant{{query: m.Str(1), subtitle: m.Str(2)}}
}

var (
	reIndexWord  = re(`^(?:movie|film|ova|oav|ona|special|part|vol(?:ume)?|episode)(?:\s*\d+)?$|^\d+$`, "i")
	reIndexWord2 = re(`^(?:movie|film|ova|oav|ona|special|part)(?:\s*\d+)?$`, "i")
	reVarSplit   = re(`\s+[-–—]\s+|:\s+`, "")
	reHeadBase   = re(`\b(?:the\s+)?(?:movie|film|ova|oav|special|episode|part|vol(?:ume)?)\b.*$`, "i")
	reDashSpace  = re(`\s+[-–—]\s+`, "g")
	reArticleOf  = re(`^(?:the|a|an|of)$`, "")
)

// titleVariants: "Franchise Movie 15 - Subtitle" is "Franchise the Movie: Subtitle" in the catalog.
// If the whole name finds nothing, search on the subtitle and require the result to contain
// both the subtitle and the franchise name.
func titleVariants(media *core.Media, query string) []variant {
	if media.IsEpisode {
		return nil
	}
	var raw []string
	for _, p := range reVarSplit.Split(query) {
		if p = core.Trim(p); p != "" {
			raw = append(raw, p)
		}
	}
	indexed := false
	var parts []string
	for _, p := range raw {
		if reIndexWord2.Test(p) {
			indexed = true
		}
		if !reIndexWord.Test(p) {
			parts = append(parts, p)
		}
	}
	if len(parts) < minSubtitleParts {
		return nil
	}
	head := parts[0]
	tail := core.Trim(strings.Join(parts[1:], " "))
	headBase := core.Trim(reHeadBase.ReplaceStr(head, ""))
	nTail, nHead := normTitle(tail), normTitle(headBase)
	shortOk := indexed && media.Year0() != 0 && u16len(nTail) >= minShortTailLen
	if !shortOk && (u16len(nTail) < minTailLen || len(words(tail)) < minTailWords) {
		return nil
	}
	contain := []string{nTail}
	if u16len(nHead) >= minHeadLen {
		contain = []string{nTail, nHead}
	}
	var out []variant
	if headBase != "" {
		out = append(out, variant{query: headBase + " " + tail, contain: contain})
	}
	out = append(out, variant{query: tail, contain: contain})
	need := needWordsNoYear
	if media.Year0() != 0 {
		need = needWordsWithYear
	}
	if shortOk || len(words(tail)) >= need {
		out = append(out, variant{query: tail, first: indexed && media.Year0() != 0})
	}
	return out
}
