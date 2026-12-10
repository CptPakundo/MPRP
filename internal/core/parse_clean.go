package core

import (
	"strings"

	"github.com/CptPakundo/MPRP/internal/jsre"
)

// ---- release-name parsing ------------------------------------------------------------

// editionWords name a version of a film or show, not how the file was made. They end the name like a technical tag,
// unless the year or the episode follows them ("Title EXTENDED 2020 1080p", "Show UNCUT S01E02"): see dropEdition.
const editionWords = `extended|unrated|uncut|uncensored|remastered|dubbed|subbed|vostfr|imax|criterion|theatrical`

var strongRe = re(`^(?:`+strings.Join([]string{
	`(?:360|480|576|720|1080|1440|2160|4320)[pi]`, `[248]k`, `uhd`, `\d{3,4}x\d{3,4}`,
	`bluray|bdrip|brrip|bdremux|remux|web-dl|webdl|webrip|web-rip|hdtv|pdtv|dvdrip|dvdscr|dvd5|dvd9|dvdr|bdmv|hddvd|r5|hdrip|hdcam|hdts|telesync|camrip|vhsrip|tvrip|satrip|uhdrip|webhd`,
	`x26[45]|h26[45]|hevc|avc|xvid|divx|av1|vp9|10bits?|8bits?|hi10p?|hi444p?`,
	`aac\d?(?:\.\d)?|mp3|opus|ac3|eac3|e-ac-3|dts(?:-hd|-x|-es)?|truehd|flac|atmos|lpcm|ddp?\+?\d?(?:\.\d)?`,
	`hdr(?:10(?:\+|plus)?)?|dovi|hlg|sdr`,
	`stabili[sz]ed|upscaled|deinterlaced|dcp|pcm(?:\d(?:\.\d)?)?|readnfo|repack|proper|multi|multisub|engsub|hardsub|softsub|dualaudio|rerip`,
	editionWords,
}, "|")+`)$`, "i")

// editionRe is one edition word; editionTailRe what may stand between edition words and the marker after them
// ("Extended Cut", "Uncut -").
var (
	editionRe     = re(`^(?:`+editionWords+`)$`, "i")
	editionTailRe = re(`^(?:cut|edition|version|-)$`, "i")
)

// Ambiguous words are only junk when they sit right before a strong marker ("AMZN WEB-DL").
var ambiguousRe = re(`^(?:web|dvd|bd|hd|dv|amzn|nf|dsnp|hulu|hmax|atvp|pcok|cr|[1-9]\.[01])$`, "i")

// Scene tags that are real words, so only junk right after the year or right before a technical marker.
var sceneRe = re(`^(?:internal|limited|retail|festival|final\.?cut)$`, "i")

// mediaExtRe finds the end of a file name that looks like an extension: a dot and one to five letters or digits, and
// at least one of them a letter (mediaExt checks that): "Show.S01E02.mkv" and "Movie.mp4" yes, "Movie.2020" no.
var (
	mediaExtRe     = re(`\.[A-Za-z0-9]{1,5}$`, "")
	mediaExtLetter = re(`[A-Za-z]`, "")
)

// mediaExt is base's extension with its dot ("" when it has none).
func mediaExt(base string) string {
	if m := mediaExtRe.Exec(base); m != nil && mediaExtLetter.Test(m.Str(0)) {
		return m.Str(0)
	}
	return ""
}

var smallWords = map[string]bool{"a": true, "an": true, "and": true, "as": true, "at": true, "but": true, "by": true, "for": true, "in": true, "nor": true, "of": true, "on": true, "or": true, "the": true, "to": true, "vs": true}

var (
	reBareLead  = re(`^[(\[{]+|[)\]}]+$`, "g")
	reHyphenEnd = re(`-[A-Za-z0-9]+$`, "")
	reYear      = re(`^(?:19|20)\d{2}$`, "")
)

// soh marks a dot that protect keeps from becoming a space (5.1, S.W.A.T.); tidy and bare turn it back into ".".
const soh = "\u0001"

func bare(t string) string { return strings.ReplaceAll(reBareLead.ReplaceStr(t, ""), soh, ".") }

func isStrong(t string) bool {
	b := bare(t)
	if strongRe.Test(b) {
		return true
	}
	base := reHyphenEnd.ReplaceStr(b, "") // "x264-GROUP"
	return base != b && strongRe.Test(base)
}

func isYear(t string) bool { return reYear.Test(bare(t)) }

// fixedRule rewrites every match of re to the literal text out.
type fixedRule struct {
	re  *jsre.Regexp
	out string
}

var (
	rpReleaseSpelling = []fixedRule{
		{re(`\bblu[ .-]?ray\b`, "gi"), "BluRay"},
		{re(`\bweb[ .-]?dl\b`, "gi"), "WEB-DL"},
		{re(`\bweb[ .-]?rip\b`, "gi"), "WEBRip"},
		{re(`\bbd[ .-]?rip\b`, "gi"), "BDRip"},
		{re(`\bbr[ .-]?rip\b`, "gi"), "BRRip"},
	}
	// A date. Not part of a longer number: "2024.05.01" yes, "12024.05.01" and "2024.05.011" no.
	rpDaily         = re(`(?<!\d)((?:19|20)\d\d)[.-](0[1-9]|1[0-2])[.-](0[1-9]|[12]\d|3[01])(?=\D|$)`, "g")
	rpDts           = re(`\bdts[ .-]?(hd|x|es)\b`, "gi")
	rpAudioSpelling = []fixedRule{
		{re(`\bdolby[ .-]?vision\b`, "gi"), "DoVi"},
		{re(`\bdual[ .-]?audio\b`, "gi"), "DualAudio"},
	}
	rpH26x = re(`\b([hx])[ .]?(26[45])\b`, "gi")
	// A single digit, a dot, a single digit: "5.1" yes, "25.1" and "5.12" no.
	rpDigitDot = re(`(?<!\d)(\d)\.(\d)(?=\D|$)`, "g")
	// An acronym: single letters each followed by a dot, not followed by more letters. "A.B.C." and "A.B.C" yes;
	// "A.B.CD" stops at "A.B.". Group 2 is the final dot, if there is one.
	rpAcronym = re(`(?<![A-Za-z])((?:[A-Za-z]\.)+[A-Za-z])(?:(\.)|(?=[^A-Za-z0-9]|$))`, "g")
	// A dot that is not followed by white space (the end counts): "a.b" and "a." yes, "a. b" no.
	rpDot = re(`\.(?=\S|$)`, "g")
)

func applyFixed(s string, rules []fixedRule) string {
	for _, r := range rules {
		s = r.re.ReplaceStr(s, r.out)
	}
	return s
}

func protect(s string) string {
	s = strings.ReplaceAll(s, "_", " ")
	s = applyFixed(s, rpReleaseSpelling)
	s = rpDaily.ReplaceStr(s, "$1-$2-$3") // daily shows: 2024.05.01
	s = rpDts.ReplaceStr(s, "DTS-$1")
	s = applyFixed(s, rpAudioSpelling)
	s = rpH26x.ReplaceStr(s, "$1$2")
	s = rpDigitDot.ReplaceStr(s, "$1"+soh+"$2")           // keep 5.1 / 7.1 intact
	s = rpAcronym.Replace(s, func(m *jsre.Match) string { // S.W.A.T. / S.H.I.E.L.D. stay acronyms
		out := strings.ReplaceAll(m.Str(1), ".", soh)
		if m.Str(2) != "" {
			out += soh + " "
		}
		return out
	})
	return rpDot.ReplaceStr(s, " ")
}

var (
	reHasLower = re(`[a-z]`, "")
)

func titleCase(str string) string {
	if str != Lower(str) || !reHasLower.Test(str) {
		return str // only fix all-lowercase names
	}
	words := strings.Split(str, " ")
	for i, w := range words {
		if i > 0 && smallWords[w] {
			continue
		}
		words[i] = firstRuneUpper(w)
	}
	return strings.Join(words, " ")
}

var (
	tdWS = re(`\s+`, "g")
	// A hyphen and white space between a letter and a capital: "Show- Subtitle" yes, "Show - Subtitle" (a space before
	// the hyphen) and "Show- subtitle" (no capital after) no. Both neighbours are only looked at.
	tdHyphen = re(`(?<=\p{L})-\s+(?=\p{Lu})`, "gu")
	tdSpaceQ = re(`\s+([?!])`, "g")
	tdEdges  = re(`^[\s\-–_.]+|[\s\-–_.]+$`, "g")
)

func tidy(s string) string {
	s = strings.ReplaceAll(s, soh, ".")
	s = tdWS.ReplaceStr(s, " ")
	s = tdHyphen.ReplaceStr(s, ": ") // "Show- Subtitle": a ":" the file system wouldn't allow
	s = tdSpaceQ.ReplaceStr(s, "$1") // "Title ?"
	return tdEdges.ReplaceStr(s, "")
}

// cleanTitle joins title words into one tidy, title-cased string.
func cleanTitle(tokens []string) string { return titleCase(tidy(strings.Join(tokens, " "))) }

// Scene names without spaces or dots ("h-mongol1080-x264", "title-1080p-x264-grp"): hyphens separate words, and a
// resolution glued to the title ("mongol1080") is split off. A 1-2 letter first word is then a group tag.
var (
	// A name, a resolution, then a hyphen or the end: "mongol1080" and "mongol1080-x264" yes, "mongol1080p" and "ab1080"
	// (fewer than three letters) no. What follows the resolution is only looked at.
	glued      = re(`^(.*[A-Za-z]{3,})(480|576|720|1080|1440|2160)(?=-|$)`, "")
	sceneSpace = re(`[\s._]`, "")
	sceneShort = re(`^[A-Za-z]{1,2}$`, "")
	reVersion  = re(`^v\d{1,2}$`, "i")
)

// minSceneHyphens is how many hyphens a name needs to be read as a scene name when no "1080-p" style group was glued.
const minSceneHyphens = 3

func sceneNormalize(base string) string {
	hy := strings.Count(base, "-")
	if sceneSpace.Test(base) || hy < 1 {
		return base
	}
	var parts []string
	didGlue := false
	for _, p := range strings.Split(base, "-") {
		if g := glued.Exec(p); g != nil && g.Str(0) == p {
			didGlue = true
			parts = append(parts, g.Str(1), g.Str(2)+"p")
		} else {
			parts = append(parts, p)
		}
	}
	if !didGlue && hy < minSceneHyphens {
		return base
	}
	if didGlue && len(parts) > 2 && sceneShort.Test(parts[0]) {
		parts = parts[1:]
	}
	return strings.Join(parts, " ")
}

// "Show Title v3": a release revision (v2, v3...) trailing the title is not part of the name.
func stripVersion(tokens []string) []string {
	t := append([]string(nil), tokens...)
	for len(t) > 1 && reVersion.Test(bare(t[len(t)-1])) {
		t = t[:len(t)-1]
	}
	return t
}

var (
	psBracket     = re(`\[([^\]]*)\]|\(([^)]*)\)`, "g")
	psYearOnly    = re(`^\s*(?:19|20)\d{2}\s*$`, "")
	psHex8        = re(`^[0-9A-Fa-f]{8}$`, "")
	psOpenBracket = re(`\[[^\]]*$`, "")
	psSeasonWord  = re(`^season$`, "i")
	psSeasonNum   = re(`^\d{1,2}$`, "")
	psAfterJunk   = re(`^\(?v\d\)?$|^(?:end|final|fin)$|^\d$`, "i")
	psSiteTitle   = re(`^(?:ign|gamespot|polygon|youtube|yts|rarbg|ettv|eztv|vtv|publichd)$`, "i")
	psParenYear   = re(`^\(\d{4}\)$`, "")
	psTailDigit   = re(`^[1-9]$`, "")
	psTailWord    = re(`^\p{L}{2,}$`, "u")
)

// tailDigit: "Show.Name.2": a lone 1-9 after the title words may be a part number or part of the name ("Show
// Name 9"); the file's own title keeps it, and a catalog title that continues the name replaces it.
func tailDigit(after []string) string {
	last := ""
	if len(after) > 0 {
		last = bare(after[len(after)-1])
	}
	if len(after) >= 2 && psTailDigit.Test(last) && psTailWord.Test(bare(after[len(after)-2])) {
		return last
	}
	return ""
}

// smartTokens protects the dots that belong to the name, drops bracketed release tags and splits what is left into
// words.
func smartTokens(base string, cfg *Config) []string {
	s := protect(sceneNormalize(base))
	s = psBracket.Replace(s, func(m *jsre.Match) string {
		inner := m.Str(2)
		if m.Has(1) {
			inner = m.Str(1)
		}
		if psYearOnly.Test(inner) {
			return " (" + trim(inner) + ") " // "[1984]" is a year
		}
		if in := trim(inner); feSE.Test(in) || feNxM.Test(in) {
			return " " + in + " " // "[S01E02]" is the episode, not a tag
		}
		whole := m.Str(0)
		if strings.HasPrefix(whole, "[") && cfg.IgnoreBrackets {
			return " "
		}
		toks := fields(inner)
		if len(toks) == 1 && (ambiguousRe.Test(toks[0]) || psHex8.Test(toks[0])) {
			return " " // [AMZN], [92FB308F]
		}
		for _, t := range toks {
			if isStrong(t) {
				return " "
			}
		}
		return whole
	})
	s = psOpenBracket.ReplaceStr(s, " ") // a tag cut off before its closing bracket: "[DarkDream"
	s = trim(tdWS.ReplaceStr(s, " "))

	return splitFilter(s, " ")
}

// markers are the index of the first year (from the second token on, before any episode) and of the episode marker;
// len(tokens) for one that is not there.
func markers(tokens []string) (year, ep int) {
	ep = len(tokens)
	if m := findEpisode(tokens, ep); m != nil {
		ep = m.idx
	}
	for year = 1; year < ep; year++ {
		if isYear(tokens[year]) {
			return year, ep
		}
	}
	return len(tokens), ep
}

// dropEdition takes the edition note right before the first year and right before the episode out of the name
// ("Title EXTENDED 2020", "Show.2010.Uncut.S01E02"). Anywhere else an edition word ends the name, as a technical tag does.
func dropEdition(tokens []string) []string {
	year, ep := markers(tokens)
	for _, end := range []int{ep, year} { // the later one first: dropping words does not move the earlier
		if end >= len(tokens) {
			continue // no marker: an edition word at the end of the name is no note
		}
		start := end
		for start > 1 && (editionRe.Test(bare(tokens[start-1])) || editionTailRe.Test(bare(tokens[start-1]))) {
			start--
		}
		for start < end && !editionRe.Test(bare(tokens[start])) {
			start++ // "The Final Cut 2020": no edition word before the "Cut"
		}
		if start == end {
			continue
		}
		if end == year {
			tokens[end] = "(" + bare(tokens[end]) + ")" // the release year, as if in brackets
		}
		tokens = append(tokens[:start], tokens[end:]...)
	}
	return tokens
}

// technicalCut returns the tokens without scene tags and the index where the technical tags ("1080p", "x264", ...)
// begin; the title and episode information sit before it.
func technicalCut(tokens []string) ([]string, int) {
	tokens = dropEdition(tokens)
	cut := len(tokens)
	for i := 1; i < len(tokens); i++ {
		if isStrong(tokens[i]) {
			cut = i
			break
		}
	}
	// "Title 2026 iNTERNAL 2160p" / "Title iNTERNAL 1080p": drop the scene tag so it isn't left in the title.
	for j := cut - 1; j >= 1; j-- {
		if cut < len(tokens) && sceneRe.Test(bare(tokens[j])) && (isYear(tokens[j-1]) || j+1 == cut || (j+1 < len(tokens) && isYear(tokens[j+1]))) {
			tokens = append(tokens[:j], tokens[j+1:]...)
			cut--
		}
	}
	if cut < len(tokens) {
		for cut > 1 && ambiguousRe.Test(bare(tokens[cut-1])) {
			cut--
		}
	}
	return tokens, cut
}

// Advertising around a name: every rule is here, and stripAds applies them. A site is written with dots, so a name that
// is only a web name ("Sample.com (2001)") must not be taken for one.
const (
	// siteBody is a web address without its ending ("www.sample.", "sample.site."); the endings follow.
	siteBody = `(?:https?:\/\/)?(?:www\.)?[\w-]+(?:\.[\w-]+)*\.`
	// Inside brackets any short ending shows it is a site.
	adBracketEnding = `(?:com|net|org|io|me|to|cc|tv|info|mx|ag|lol|cz|ru)`
	// Without brackets and "www." a site is one word and com, net or org: a language tag ("CZ-GRP", "RU") or a group
	// is no site, and "to", "me", "tv" or "in" could end a real name.
	plainSite = `[\w-]+\.(?:com|net|org)`
)

var (
	// A site in square or round brackets in front, then its dashes and white space, up to the first real character:
	// "[site.com] - Title" and "(site.net) Title" yes (the title is not removed), "[Group] Title" no.
	adBracketed = re(`^\s*[\[(]\s*`+siteBody+adBracketEnding+`\s*[\])]\s*[-–—:]*\s*(?=\S)`, "i")
	// "www.site.com - Title" yes, "www.site.com Title" no.
	adWww = re(`^\s*(?:https?:\/\/)?www\.[\w-]+(?:\.[\w-]+)*\.[a-z]{2,4}\s*[-–—:]+\s*(?=\S)`, "i")
	// "site.com - Title" yes, "site.com Title" and "site.com-Title" no.
	adPlainSite = re(`^\s*`+plainSite+`\s+[-–—]+\s+(?=\S)`, "i")
	// "@channel - Title", "@channel | Title" and "@channel: Title" yes, "@channel Title" (the channel may be the show's
	// own name) and "@channel-Title" no.
	adChannel = re(`^\s*@[\w-]+(?:\s+[-–—|]+|:)\s+(?=\S)`, "")
	// "Title - site.com" at the end.
	adSiteAfterDash = re(`\s+[-–—]+\s+`+plainSite+`\s*$`, "i")
	// "Title Full Movie Download", "Title full movie online free", "Title Full Movie HD" at the end; "Title Full Movie"
	// alone could be a title.
	adFullMovie = re(`[\s._]+full[\s._]+movie(?:[\s._]+(?:download|online|free|hd))+\s*$`, "i")
)

// stripAds takes the advertising off a name: a site or a channel in front, a site or "Full Movie Download" and the like
// at the end.
func stripAds(base string) string {
	base = adWww.ReplaceStr(adBracketed.ReplaceStr(base, ""), "")
	// Without brackets and "www." the front text is only an advert when a title follows it: "Sample.com - S01E02" is a
	// show named Sample.com, "@sample S01E02" one named @sample.
	for _, ad := range []*jsre.Regexp{adPlainSite, adChannel} {
		if m := ad.Exec(base); m != nil {
			if rest := u16slice(base, u16len(m.Str(0)), toEnd); titleFollows(rest) {
				base = rest
			}
		}
	}
	return adFullMovie.ReplaceStr(adSiteAfterDash.ReplaceStr(base, ""), "")
}

// adPartOnly is a part number alone ("Part 1"), which is no title.
var adPartOnly = re(`^(?:part|pt)\.?\s*\d{1,2}$`, "i")

// titleFollows tells whether rest starts with a title, and not with a year, a technical tag or an episode marker, nor is
// only "Special 03", "OVA 2" or "Part 1".
func titleFollows(rest string) bool {
	rest = reDotUnder.ReplaceStr(rest, " ")
	// as after a title and a dash, where the marker may be "- 05"; a marker at the start of rest is at 1 or 2
	words := append([]string{"", "-"}, fields(rest)...)
	year, ep := markers(words)
	return len(words) > 2 && min(year, ep) > 2 && !isStrong(words[2]) && !nsWords.Test(rest) && !adPartOnly.Test(rest)
}

var (
	bnBracket = re(`\[[^\]]*\]`, "g")
)

func basicName(base string, cfg *Config) string {
	name := base
	if cfg.IgnoreBrackets {
		name = bnBracket.ReplaceStr(name, "")
	}
	if cfg.ReplaceUnderscore {
		name = strings.ReplaceAll(name, "_", " ")
	}
	if cfg.ReplaceDots {
		name = strings.ReplaceAll(name, ".", " ")
	}
	return trim(tdWS.ReplaceStr(name, " "))
}
