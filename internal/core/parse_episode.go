package core

import (
	"strings"

	"github.com/CptPakundo/MPRP/internal/jsre"
)

// Production-style episode codes such as AB001, CD012, EF150, OVA01.
// (Not season markers like S14, E03/EP03, or things like CD2 / VOL12 / DVD5.)
// A code is one to four capitals and two to four digits ("AB001", "OVA01"), unless codeNotRe matches it too ("S14",
// "EP03", "CD2" and "DVD05" are not codes).
var (
	codeShape = re(`^[A-Z]{1,4}\d{2,4}$`, "")
	codeNotRe = re(`^(?:S\d{1,2}$|EP?\d|(?:CD|DVD|VOL|PT|HD|UHD|NO|ID|TV)\d)`, "")
)

func isCode(s string) bool { return codeShape.Test(s) && !codeNotRe.Test(s) }

type epMatch struct {
	idx, length int
	season      int
	episode     int
	parts       []string
	code        bool
	codeText    string
	anime       bool
	date        bool
}

var (
	feSE      = re(`^s(\d{1,2})((?:-?e\d{1,4})+)(?:v\d)?$`, "i")
	feNxM     = re(`^(\d{1,2})x(\d{2,3})$`, "i")
	feDate    = re(`^((?:19|20)\d\d)-(\d\d)-(\d\d)$`, "")
	feESx     = re(`^([A-Za-z]{2,4})x(\d{1,3})$`, "")
	feESxBad1 = re(`^(?:x|h)$`, "i")
	feESxBad2 = re(`^(?:web|dvd|hd|uhd|bd|ac|dd|dts)$`, "i")
	feSeason  = re(`^s(\d{1,2})$`, "i")
	feDigits4 = re(`^\d{1,4}$`, "")
	feEp      = re(`^e(?:p(?:isode)?)?(\d{1,4})$`, "i")
	feE       = re(`^e(?:p(?:isode)?)?(\d{1,4})(?:-e(\d{1,4}))?(?:v\d)?$`, "i")
	feEpWord  = re(`^(?:ep|episode)\.?$`, "i")
	feJp      = re(`^第?(\d{1,4})[話话集]$`, "")
	// The number after a dash: up to three digits, or four that are not a year or a resolution ("Title - 05" and
	// "Show - 1087" yes, "Title - 2024" and "Title - 1080" no: feDashNotEp matches those four digits).
	feDashEp    = re(`^(\d{1,3}|\d{4})(?:v\d)?$`, "i")
	feDashNotEp = re(`^(?:(?:19|20)\d\d|1080|1440|2160|4320)$`, "")
)

// A release revision glued to an episode number ("06v2", "E05v3", "AB001v2", "第5話v2") is not part of it.
var feVersion = re(`^(.*[\d話话集])v\d{1,2}$`, "i")

// epToken is a token as findEpisode reads it: bare, without a glued release revision.
func epToken(t string) string {
	b := bare(t)
	if m := feVersion.Exec(b); m != nil {
		return m.Str(1)
	}
	return b
}

// findEpisode finds an episode marker among tokens[1..cut).
func findEpisode(tokens []string, cut int) *epMatch {
	for i := 1; i < cut; i++ {
		b := epToken(tokens[i])
		next := ""
		if i+1 < cut {
			next = epToken(tokens[i+1])
		}
		if m := feSE.Exec(b); m != nil {
			return seasonEpisodeMatch(i, m)
		}
		if m := feNxM.Exec(b); m != nil {
			return &epMatch{idx: i, length: 1, season: atoi(m.Str(1)), episode: atoi(m.Str(2)), parts: []string{"S" + pad2s(m.Str(1)) + "E" + m.Str(2)}}
		}
		if m := feDate.Exec(b); m != nil { // "Show 2024-05-01 Guest": a dated episode
			return &epMatch{idx: i, length: 1, season: NA, episode: NA, parts: []string{b}, date: true}
		}
		// Production-code episode: "ESx02" (Extra Stage, episode 2). The letters name the season entry, like "AB001".
		if m := feESx.Exec(b); m != nil && !feESxBad1.Test(m.Str(1)) && !feESxBad2.Test(m.Str(1)) {
			code := strings.ToUpper(m.Str(1)) + padStart3(m.Str(2))
			return &epMatch{idx: i, length: 1, season: NA, episode: atoi(m.Str(2)), parts: []string{"E" + pad2s(m.Str(2))}, code: true, codeText: code, anime: true}
		}
		// Standalone season marker followed by an episode: "S14 - AB001", "S02 - 05", "S02 E05"
		if m := feSeason.Exec(b); m != nil {
			if e := seasonThenEpisode(tokens, i, cut, atoi(m.Str(1))); e != nil {
				return e
			}
			continue // "S02" with no episode (e.g. a season pack) is just part of the title
		}
		if m := feE.Exec(b); m != nil { // E03, Ep03, Episode03, E03-E04 (v2 = a re-release)
			part := "E" + pad2s(m.Str(1))
			if m.Has(2) {
				part += "E" + pad2s(m.Str(2))
			}
			return &epMatch{idx: i, length: 1, season: NA, episode: atoi(m.Str(1)), parts: []string{part}}
		}
		if feEpWord.Test(b) && feDigits4.Test(next) { // "Episode 3", "Ep 03"
			return &epMatch{idx: i, length: 2, season: NA, episode: atoi(next), parts: []string{"E" + pad2s(next)}}
		}
		if m := feJp.Exec(b); m != nil { // 第28話 / 1000話
			return &epMatch{idx: i, length: 1, season: NA, episode: atoi(m.Str(1)), parts: []string{"E" + pad2s(m.Str(1))}, anime: true}
		}
		if b == "-" {
			if m := feDashEp.Exec(next); m != nil && !feDashNotEp.Test(m.Str(1)) { // anime: "Title - 05", "Show - 1087"
				return &epMatch{idx: i, length: 2, season: NA, episode: atoi(m.Str(1)), parts: []string{"E" + pad2s(m.Str(1))}, anime: true}
			}
			if isCode(next) { // "Title - AB001"
				return &epMatch{idx: i, length: 2, season: NA, episode: digitsOf(next), parts: []string{next}, code: true, codeText: next, anime: true}
			}
		}
	}
	return nil
}

// seasonEpisodeMatch is the match of "S02E05" (or "s01e05-e06") at token i, m being feSE's.
func seasonEpisodeMatch(i int, m *jsre.Match) *epMatch {
	eps := "" // "S2E5" is shown as S02E05, "s01e05-e06" as S01E05E06
	for _, n := range strings.FieldsFunc(strings.ToLower(m.Str(2)), func(r rune) bool { return r == 'e' || r == '-' }) {
		eps += "E" + pad2s(n)
	}
	return &epMatch{idx: i, length: 1, season: atoi(m.Str(1)), episode: digitsOf(m.Str(2)),
		parts: []string{"S" + pad2s(m.Str(1)) + eps}}
}

// seasonThenEpisode reads the episode that follows the standalone season marker at token i: "S14 - AB001",
// "S02 - 05", "S02 E05". It returns nil when no episode follows.
func seasonThenEpisode(tokens []string, i, cut, season int) *epMatch {
	j := i + 1
	for j < cut && bare(tokens[j]) == "-" {
		j++
	}
	t := ""
	if j < cut {
		t = epToken(tokens[j])
	}
	if feDigits4.Test(t) {
		return &epMatch{idx: i, length: j - i + 1, season: season, episode: atoi(t), parts: []string{"S" + pad2n(season) + "E" + pad2s(t)}}
	}
	if m2 := feEp.Exec(t); m2 != nil {
		return &epMatch{idx: i, length: j - i + 1, season: season, episode: atoi(m2.Str(1)), parts: []string{"S" + pad2n(season) + "E" + pad2s(m2.Str(1))}}
	}
	if isCode(t) {
		return &epMatch{idx: i, length: j - i + 1, season: season, episode: digitsOf(t), parts: []string{"S" + pad2n(season), t}, code: true, codeText: t, anime: true}
	}
	return nil
}

// padStart3Width is the width padStart3 pads to.
const padStart3Width = 3

func padStart3(s string) string {
	for len(s) < padStart3Width {
		s = "0" + s
	}
	return s
}

func parseSmart(base string, cfg *Config) *Media {
	tokens := smartTokens(base, cfg)
	if len(tokens) == 0 {
		return nil
	}
	tokens, cut := technicalCut(tokens)
	if ep := findEpisode(tokens, cut); ep != nil {
		return episodeMedia(tokens, cut, ep)
	}
	return movieMedia(tokens, cut)
}

// episodeMedia builds the Media of a name with an episode marker at ep.
func episodeMedia(tokens []string, cut int, ep *epMatch) *Media {
	titleTokens := append([]string(nil), tokens[:ep.idx]...)
	after := append([]string(nil), tokens[ep.idx+ep.length:cut]...)
	season := ep.season
	year := NA
	after = joinDoubleEpisode(ep, after)

	for len(titleTokens) > 0 && titleTokens[len(titleTokens)-1] == "-" {
		titleTokens = titleTokens[:len(titleTokens)-1]
	}
	if len(titleTokens) > 1 && isYear(titleTokens[len(titleTokens)-1]) {
		year = atoi(bare(titleTokens[len(titleTokens)-1]))
		titleTokens = titleTokens[:len(titleTokens)-1]
	}
	if !has(season) && len(titleTokens) >= 2 {
		sw := titleTokens[len(titleTokens)-2:]
		if psSeasonWord.Test(bare(sw[0])) && psSeasonNum.Test(bare(sw[1])) {
			season = atoi(bare(sw[1]))
			titleTokens = titleTokens[:len(titleTokens)-2]
		}
	}
	after, year = yearAmongWords(after, year)

	parts := ep.parts
	if has(season) && !has(ep.season) { // "Season 2" words found before an E05-style marker
		if ep.code {
			parts = append([]string{"S" + pad2n(season)}, parts...)
		} else {
			parts = []string{"S" + pad2n(season) + "E" + pad2n(ep.episode)}
		}
	}
	td := tailDigit(after)
	kept := dropAfterJunk(after, td)
	o := newMedia()
	o.Title = cleanTitle(stripVersion(titleTokens))
	o.Year = year
	o.Season = season
	o.Episode = ep.episode
	o.Parts = parts
	o.EpTitle = psSiteTitle.ReplaceStr(cleanTitle(kept), "")
	o.IsEpisode = true
	o.AnimeHint = ep.anime
	o.Code = ep.codeText
	if td != "" {
		o.EpTitleBase = cleanTitle(after[:len(after)-1])
	}
	return o.finish()
}

// joinDoubleEpisode: "S01E05 - S01E06" is a double episode, not an episode titled "S01E06". It adds the second
// episode to ep.parts and returns the words after it.
func joinDoubleEpisode(ep *epMatch, after []string) []string {
	if has(ep.season) && len(ep.parts) == 1 {
		k := 0
		for k < len(after) && bare(after[k]) == "-" {
			k++
		}
		if k < len(after) {
			if m := feSE.Exec(bare(after[k])); m != nil && atoi(m.Str(1)) == ep.season && digitsOf(m.Str(2)) > ep.episode {
				ep.parts = []string{ep.parts[0] + "E" + pad2n(digitsOf(m.Str(2)))}
				after = after[k+1:]
			}
		}
	}
	return after
}

// yearAmongWords takes the first year out of the words after the episode marker; it becomes the year unless one is
// already known.
func yearAmongWords(after []string, year int) ([]string, int) {
	yi := -1
	for k, t := range after {
		if isYear(t) {
			yi = k
			break
		}
	}
	if yi >= 0 {
		if !has(year) {
			year = atoi(bare(after[yi]))
		}
		after = append(after[:yi:yi], after[yi+1:]...)
	}
	return after, year
}

// dropAfterJunk keeps the words after the episode marker that are not revision or finale tags; td is tailDigit's.
func dropAfterJunk(after []string, td string) []string {
	var kept []string
	for k, t := range after {
		if !psAfterJunk.Test(bare(t)) || (k == len(after)-1 && td != "") {
			kept = append(kept, t)
		}
	}
	return kept
}

// maxEditionTokens is the most words after a parenthesised year that still count as an edition note.
const maxEditionTokens = 4

// movieMedia builds the Media of a name without an episode marker.
func movieMedia(tokens []string, cut int) *Media {
	titleTokens := append([]string(nil), tokens[:cut]...)
	year := NA
	if cut < len(tokens) {
		for i := cut - 1; i >= 1; i-- {
			if isYear(titleTokens[i]) {
				year = atoi(bare(titleTokens[i]))
				// "Title 1994 DC 1080p", "Title 2019 KOREAN 1080p": what sits between the year and the technical tags is
				// an edition or language note, never part of the name.
				titleTokens = titleTokens[:i]
				break
			}
		}
	} else {
		last := titleTokens[len(titleTokens)-1]
		if len(titleTokens) > 1 && psParenYear.Test(last) && isYear(last) {
			year = atoi(bare(last))
			titleTokens = titleTokens[:len(titleTokens)-1]
		} else {
			// "Movie Title (1982) Final Cut": a parenthesised year ends the title; the words after it are an edition note.
			for i := len(titleTokens) - 2; i >= 1; i-- {
				if psParenYear.Test(titleTokens[i]) && isYear(titleTokens[i]) && len(titleTokens)-i <= maxEditionTokens {
					year = atoi(bare(titleTokens[i]))
					tail := titleTokens[i+1:]
					titleTokens = titleTokens[:i]
					// "Show (2010) - Special 01" names a special, not an edition: keep it for NamedSpecial
					if t := strings.Join(tail, " "); nsWords.Test(t) {
						titleTokens = append(titleTokens, tail...)
					}
					break
				}
			}
		}
	}
	o := newMedia()
	o.Title = cleanTitle(stripVersion(titleTokens))
	o.Year = year
	return o.finish()
}
