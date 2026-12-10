// Package artwork finds cover art, catalog names and episode titles for the file being watched.
package artwork

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/jsre"
)

func re(p, flags string) *jsre.Regexp { return jsre.MustCompile(p, flags) }

func u16len(s string) int { return core.U16Len(s) }

// How close a title must be before a name counts as the same (the gates of match, in the order they are tried).
const (
	// minSpellingLen is the shortest wanted title that may match a close spelling; minSpellingName is the same for
	// the candidate's name.
	minSpellingLen  = 5
	minSpellingName = 5
	// minPrefixLen, minSubtitleLen and minAliasLen are the shortest wanted title for the prefix, subtitle and alias
	// matches; minSupersetWords is the fewest words for the superset match.
	minPrefixLen     = 7
	minSubtitleLen   = 8
	minAliasLen      = 5
	minSupersetWords = 3
	// maxExtraWords is how many more words a superset match may have than the title.
	maxExtraWords = 3
	// minOneEditLen is the shortest word (in UTF-16 units) that a single letter may differ in.
	minOneEditLen = 6
	// minFuzzyWordLen is the shortest word compared by its bigram score instead of exactly.
	minFuzzyWordLen = 4
	// yearTolerance is how many years apart two years may be and still be "the same year".
	yearTolerance = 1
	// noYearSort is the year a candidate without one sorts by (after every real year).
	noYearSort = 9999
	// runtimeTolerance is how far (as a share) a candidate's runtime may differ from the file's.
	runtimeTolerance = 0.3
	// Bigram (dice) scores: the overall score a name with another word count must reach, the score of one word
	// against its counterpart, and the score a close spelling must reach.
	lengthMismatchScore = 0.93
	wordDiceScore       = 0.75
	spellingScore       = 0.85
)

// ---- title matching ------------------------------------------------------------------

var (
	reMarks      = re(`\p{M}`, "gu")
	reAmpPlus    = re(`[&+]`, "g")
	reArticle    = re(`^\s*(?:the|a|an)\s+`, "")
	reOrdNum     = re(`\b(\d{1,2})(?:st|nd|rd|th)\b`, "g")
	reOrdWord    = re(`\b(first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth)\b`, "g")
	reNonAN      = re(`[^\p{L}\p{N}]+`, "gu")
	reDigits     = re(`\d+`, "g")
	reColonSplit = re(`:|\s[-–]\s`, "")
	reHasSub     = re(`^[^:]*:|\s[-–]\s`, "")
	reArt1       = re(`^(?:the|a|an)$`, "")
	reTrailPunct = re(`[^\p{L}\p{N}\s)\]]+$`, "u")
)

var ordinals = map[string]int{"first": 1, "second": 2, "third": 3, "fourth": 4, "fifth": 5, "sixth": 6, "seventh": 7, "eighth": 8, "ninth": 9, "tenth": 10}

func stripMarks(s string) string { return reMarks.ReplaceStr(jsre.NFD(s), "") }

// normTitle: lowercase, accent-insensitive, punctuation-free, keeps any script. Ordinals are unified so
// "Show Fourth Stage" == "Show 4th Stage".
func normTitle(s string) string {
	t := jsre.ToLower(stripMarks(s))
	t = reAmpPlus.ReplaceStr(t, " and ")
	t = reArticle.ReplaceStr(t, "")
	t = reOrdNum.ReplaceStr(t, "$1")
	t = reOrdWord.Replace(t, func(m *jsre.Match) string { return strconv.Itoa(ordinals[m.Str(0)]) })
	return reNonAN.ReplaceStr(t, "")
}

// plain: Latin diacritics only (é -> e). Leaves Hebrew points and Japanese dakuten alone.
func plain(s string) string { return jsre.Compose(jsre.StripAccents(s)) }

func words(s string) []string {
	var out []string
	for _, w := range reNonAN.Split(jsre.ToLower(stripMarks(s))) {
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

func digitKey(s string) string {
	var parts []string
	for _, m := range reDigits.FindAll(s) {
		parts = append(parts, m.Str(0))
	}
	return strings.Join(parts, ",")
}

func units(s string) []uint16 { return utf16.Encode([]rune(s)) }

func dice(a, b string) float64 {
	if a == b {
		return 1
	}
	ua, ub := units(a), units(b)
	if len(ua) < 2 || len(ub) < 2 {
		return 0
	}
	grams := func(u []uint16) map[[2]uint16]int {
		m := map[[2]uint16]int{}
		for i := 0; i < len(u)-1; i++ {
			m[[2]uint16{u[i], u[i+1]}]++
		}
		return m
	}
	A, B := grams(ua), grams(ub)
	overlap := 0
	for g, n := range A {
		overlap += min(n, B[g])
	}
	return float64(2*overlap) / float64((len(ua)-1)+(len(ub)-1))
}

// Cand is one search result from a catalog.
type Cand struct {
	Titles   []string
	Year     int // 0 = unknown
	Poster   string
	URL      string
	URLLabel string
	Ref      string
	Kind     string
	ID       string // episode lookups: the catalog's own id
	Runtime  int
	Eps      int
	Alt      *core.ArtAlt
	AniInfo  *core.ArtInfo
	ViaAlias bool
	ViaRank  bool
	l0       string // titles[0] as the catalog gave it (IMDb alias check)
}

func yearClose(c *Cand, year int) bool {
	return c.Year != 0 && math.Abs(float64(c.Year-year)) <= yearTolerance
}

// oneEdit: one inserted, dropped or changed letter in a longish word ("Colour" / "Color").
func oneEdit(xs, ys string) bool {
	x, y := units(xs), units(ys)
	if len(x) < minOneEditLen || len(y) < minOneEditLen || abs(len(x)-len(y)) > 1 {
		return false
	}
	i := 0
	for i < len(x) && i < len(y) && x[i] == y[i] {
		i++
	}
	eq := func(a, b []uint16) bool {
		if len(a) != len(b) {
			return false
		}
		for k := range a {
			if a[k] != b[k] {
				return false
			}
		}
		return true
	}
	if len(x) == len(y) {
		return eq(x[min(i+1, len(x)):], y[min(i+1, len(y)):])
	}
	s, l := x, y
	if len(x) >= len(y) {
		s, l = y, x
	}
	return eq(s[min(i, len(s)):], l[min(i+1, len(l)):])
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// PickOpts are the matching options of one source.
type PickOpts struct {
	Earliest, ExactOnly, TrustAlias, Ranked bool
	Runtime                                 int
	Contain                                 []string // nil = none
}

func yr(c *Cand) int {
	if c.Year != 0 {
		return c.Year
	}
	return noYearSort
}

// dropArticle removes a leading "the", "a" or "an" from a list of words.
func dropArticle(ws []string) []string {
	var out []string
	for i, w := range ws {
		if !(i == 0 && reArt1.Test(w)) {
			out = append(out, w)
		}
	}
	return out
}

func firstSeg(n string) string { return reColonSplit.Split(n)[0] }

func anyName(c *Cand, f func(n string) bool) bool {
	for _, n := range c.Titles {
		if f(n) {
			return true
		}
	}
	return false
}

// filter keeps the candidates that satisfy keep, in order.
func filter(cands []*Cand, keep func(*Cand) bool) []*Cand {
	var out []*Cand
	for _, c := range cands {
		if keep(c) {
			out = append(out, c)
		}
	}
	return out
}

// earliest is the candidate with the lowest year (the first of equals); nil for an empty list.
func earliest(list []*Cand) *Cand {
	var best *Cand
	for _, c := range list {
		if best == nil || yr(c) < yr(best) {
			best = c
		}
	}
	return best
}

// normFull is normTitle without the ordinal and article rules.
func normFull(x string) string {
	t := jsre.ToLower(stripMarks(x))
	t = reAmpPlus.ReplaceStr(t, " and ")
	return reNonAN.ReplaceStr(t, "")
}

// trailOf is the punctuation a title ends with ("!" in "Show!").
func trailOf(x string) string {
	if m := reTrailPunct.Exec(core.Trim(x)); m != nil {
		return m.Str(0)
	}
	return ""
}
