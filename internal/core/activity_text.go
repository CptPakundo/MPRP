package core

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/CptPakundo/MPRP/internal/jsre"
)

// ---- display helpers -----------------------------------------------------------------

func jsRound(x float64) float64 { return math.Floor(x + 0.5) }

func fmtTime(ms int) string {
	total := int(math.Max(0, math.Floor(float64(ms)/MsPerSecond)))
	h := total / secondsPerHour
	mm := (total % secondsPerHour) / secondsPerMinute
	ss := total % secondsPerMinute
	if h > 0 {
		return itoa(h) + ":" + pad2n(mm) + ":" + pad2n(ss)
	}
	return itoa(mm) + ":" + pad2n(ss)
}

func ProgressBar(position, duration, width int) string {
	width = max(0, min(width, maxBarWidth)) // a hand-edited width must not panic or overflow Discord's 128 characters
	if !(duration > 0) {
		return ""
	}
	filled := int(math.Max(0, math.Min(float64(width), jsRound(float64(position)/float64(duration)*float64(width)))))
	return strings.Repeat("▰", filled) + strings.Repeat("▱", width-filled)
}

// clipText is clip for an optional text: empty stays empty.
func clipText(s string) string {
	if s == "" {
		return ""
	}
	return clip(s)
}

func clip(s string) string {
	if u16len(s) > maxTextLen {
		s = u16slice(s, 0, clippedKeep) + "..."
	}
	if n := u16len(s); n < minTextLen {
		s += strings.Repeat(string(rune(0x200B)), minTextLen-n) // zero-width spaces: Discord wants at least two characters
	}
	return s
}

// oneDecimal scales a number so that rounding to a whole number rounds it to one decimal.
const oneDecimal = 10

// toFixed1 is Number.prototype.toFixed(1): exact value, ties round up.
func toFixed1(x float64) string {
	if x < 0 {
		return strconv.FormatFloat(x, 'f', 1, 64)
	}
	r := new(big.Rat)
	r.SetFloat64(x)
	r.Mul(r, big.NewRat(oneDecimal, 1))
	r.Add(r, big.NewRat(1, 2))
	n := new(big.Int).Div(r.Num(), r.Denom()) // floor for positive numbers
	s := n.String()
	for len(s) < 2 {
		s = "0" + s
	}
	return s[:len(s)-1] + "." + s[len(s)-1:]
}

func editDistance(a, b string) int {
	ua := utf16.Encode([]rune(a))
	ub := utf16.Encode([]rune(b))
	prev := make([]int, len(ub)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ua); i++ {
		cur := make([]int, len(ub)+1)
		cur[0] = i
		for j := 1; j <= len(ub); j++ {
			c := 1
			if ua[i-1] == ub[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev = cur
	}
	return prev[len(ub)]
}

func bigrams(s string) map[[2]uint16]int {
	u := utf16.Encode([]rune(s))
	m := map[[2]uint16]int{}
	for n := 0; n < len(u)-1; n++ {
		m[[2]uint16{u[n], u[n+1]}]++
	}
	return m
}

func bigramSim(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if u16len(a) > u16len(b) && strings.Contains(a, b) && u16len(b) >= bigramContainedMin {
		return bigramContainedScore
	}
	x, y := bigrams(a), bigrams(b)
	hit := 0
	for g, n := range x {
		hit += min(n, y[g])
	}
	return float64(2*hit) / math.Max(1, float64(u16len(a)-1+u16len(b)-1))
}

var (
	reYearTail   = re(`^(.*\S)\s+((?:19|20)\d{2})$`, "")
	reSeasonPunc = re(`[:–]|\s-\s`, "")
	rePokemon    = re(`^pok.mon\b`, "i")
	reEpLabel    = re(`^E\d+$`, "i")
	reGenre      = re(`^(BW|DP|SM|HGSS|Black & White|Diamond & Pearl|Sun & Moon|HeartGold & SoulSilver)(?:\s*[:\-–]\s*(.+))?$`, "")
	rePartSuffix = re(`^(?:part|pt)(?:i|ii|iii|iv|v|vi|vii|viii|ix|[1-9]|one|two|three|four|five)$|^(?:ii|iii|iv|v|vi|vii|viii|ix|[2-9])$`, "")
	genNames     = map[string]string{"BW": "Black & White", "DP": "Diamond & Pearl", "SM": "Sun & Moon", "HGSS": "HeartGold & SoulSilver"}
)

// truthy is JavaScript truthiness for the optional numbers.
func truthy(n int) bool { return n != NA && n != 0 }

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func chooseTitle(media *Media, cfg *Config, art *Art) string {
	title := media.Title
	if title == "" {
		title = media.Display
	}
	title = catalogSpelling(title, media, cfg, art)
	return animeTitle(title, cfg, art)
}

// catalogSpelling shows a recognised title the way the catalog spells it, and a split season as "Show: Season name".
func catalogSpelling(title string, media *Media, cfg *Config, art *Art) string {
	// a Wikipedia match is named by its article's title, which is no catalog's spelling of the show
	if !(cfg.CatalogTitle && art != nil && art.Name != "" && art.Source != NameWikipedia && !strings.ContainsAny(art.Name, "()")) {
		return title
	}
	var ty *jsre.Match
	if !media.IsEpisode && !truthy(media.Year) {
		ty = reYearTail.Exec(title)
	}
	kn, kt := normKey(art.Name), normKey(title)
	same := kn == kt || (ty != nil && kn == normKey(ty.Str(1)))
	near := !same && !art.Split && u16len(kn) >= nearMinLen && u16len(kt) >= nearMinLen && abs(u16len(kn)-u16len(kt)) <= nearMaxLenDiff && editDistance(kn, kt) <= nearMaxEdits
	longer := !media.IsEpisode && art.Type == MediaMovie && u16len(kt) >= longerMinLen && strings.HasPrefix(kn, kt)
	season := ""
	if media.IsEpisode && art.Split && !same && strings.HasPrefix(kn, kt) {
		if reSeasonPunc.Test(art.Name) || art.SeasonName == "" || kn != normKey(title+art.SeasonName) {
			season = art.Name
		} else {
			season = title + ": " + art.SeasonName
		}
	}
	numbered := media.IndexTitle != "" && kn == normKey(media.IndexTitle)
	wrapped := !media.IsEpisode && art.Type == MediaMovie && u16len(kn) >= wrappedMinLen && u16len(kt) > u16len(kn) && strings.HasSuffix(kt, kn)
	if same || near || longer || wrapped || numbered {
		return art.Name
	}
	if season != "" {
		return season
	}
	return title
}

// animeTitle swaps in the English or romaji title of a recognised anime, as AnimeTitles asks ("file" keeps the
// file's own).
func animeTitle(title string, cfg *Config, art *Art) string {
	if art == nil || art.Alt == nil || cfg.AnimeTitles == AnimeTitlesFile {
		return title
	}
	english, romaji := art.Alt.English, art.Alt.Romaji
	pick := ""
	switch {
	case cfg.AnimeTitles == AnimeTitlesEnglish:
		pick = firstNonEmpty(english, romaji)
	case cfg.AnimeTitles == AnimeTitlesRomaji:
		pick = firstNonEmpty(romaji, english)
	case english != "" && romaji != "":
		f := normKey(title)
		if bigramSim(f, normKey(romaji)) > bigramSim(f, normKey(english)) {
			pick = romaji
		} else {
			pick = english
		}
	default:
		pick = firstNonEmpty(english, romaji)
	}
	if pick != "" && normText(pick) != normText(title) {
		return pick
	}
	return title
}

// infoParts reads the catalog's extra facts (RichInfo): the genres (at most two), which a film shows in its first
// line, and the info line after the season line: genres and rating for an episode, rating and director for a film.
func infoParts(media *Media, cfg *Config, art *Art) (genres, infoLine string) {
	genres, rating, director := richParts(media, cfg, art)
	if media.IsEpisode {
		infoLine = joinNonEmpty(" · ", genres, rating)
	} else {
		infoLine = joinNonEmpty(" · ", rating, director)
	}
	return genres, infoLine
}

// richParts are the catalog's extra facts with their marks: the genres (at most two), "★ 7.1" and, for a film,
// "Dir. Sample Name"; all empty with RichInfo off.
func richParts(media *Media, cfg *Config, art *Art) (genres, rating, director string) {
	var inf *ArtInfo
	if cfg.RichInfo && art != nil && art.Info != nil {
		inf = art.Info
	}
	if inf != nil {
		if len(inf.Genres) > 0 {
			g := inf.Genres
			if len(g) > 2 {
				g = g[:2]
			}
			genres = strings.Join(g, ", ")
		}
		if inf.Rating != 0 {
			rating = "★ " + toFixed1(inf.Rating)
		}
		if inf.Director != "" && !media.IsEpisode {
			director = "Dir. " + inf.Director
		}
	}
	return genres, rating, director
}

// effectiveSeason is the season an episode is shown with: the file's own, else the catalog's, else 1 for a show the
// catalog splits into seasons; NA when it has none (or the file has no episode number).
func effectiveSeason(media *Media, art *Art) int {
	effSeason := NA
	if media.IsEpisode && media.Episode != NA {
		switch {
		case media.Season != NA:
			effSeason = media.Season
		case art != nil && art.Episode != nil && art.Episode.Season != NA && !art.Episode.Absolute:
			effSeason = art.Episode.Season
		case art != nil && art.Split:
			effSeason = 1
		}
	}
	return effSeason
}

// episodeDetails is the first text line of an episode (label and episode title), the season line that goes in front
// of the info line, and eraName, which replaces the status name when a Pokémon season or era is recognised ("" if not).
func (c *lineCtx) episodeDetails() (details, seasonLine, eraName string) {
	media, cfg, art, title, effSeason, specialLabel, watching := c.media, c.cfg, c.art, c.title, c.effSeason, c.specialLabel, c.watching
	p := episodeParts(media, art, title, effSeason)
	sn, label, epTitle := p.seasonName, p.label, p.epTitle
	badge := watching && media.Episode != NA && effSeason != NA
	seasonLine = sn
	if badge && !cfg.EpisodeInDetails {
		details = joinNonEmpty(" · ", epTitle)
	} else {
		details = joinNonEmpty(" · ", label, epTitle)
	}
	if details == "" && sn != "" {
		details = sn
		seasonLine = ""
	}
	if details == "" {
		details = specialLabel // a special whose name no catalog has
	}
	return details, seasonLine, p.eraName
}

// epParts are the pieces of an episode's lines: its label ("S01E02", or a special's own words), its title, the name
// of a named season not already in the title, and the era name that replaces the status name ("" if none).
type epParts struct{ label, epTitle, seasonName, eraName string }

func episodeParts(media *Media, art *Art, title string, effSeason int) epParts {
	eraName, seasonLabel := eraAndSeasonLabel(media, art, title)
	sn := ""
	if seasonLabel != "" && !strings.Contains(normText(title), normText(seasonLabel)) {
		sn = seasonLabel
	}
	var ep *ArtEpisode
	if art != nil {
		ep = art.Episode
	}
	label := media.Label
	if media.Season == NA && effSeason != NA && reEpLabel.Test(label) {
		label = "S" + pad2n(effSeason) + "E" + pad2n(media.Episode)
	}
	return epParts{label: label, epTitle: episodeTitle(media, ep), seasonName: sn, eraName: eraName}
}

// eraAndSeasonLabel gives the era name that replaces the status name ("" if none) and the season's own name, for the
// Pokemon series whose seasons are named after their era.
func eraAndSeasonLabel(media *Media, art *Art, title string) (eraName, seasonLabel string) {
	var em *jsre.Match
	if art != nil && art.SeasonName != "" && rePokemon.Test(title) {
		em = reGenre.Exec(art.SeasonName)
	}
	if art != nil {
		seasonLabel = art.SeasonName
	}
	if em != nil {
		era := em.Str(1)
		if g, ok := genNames[era]; ok {
			era = g
		}
		seasonLabel = ""
		if em.Has(2) {
			seasonLabel = em.Str(2)
		}
		if !strings.Contains(normText(title), normText(era)) {
			eraName = title + ": " + era
		}
	}
	if em == nil && media.CodePrefix == xyCodePrefix && media.Episode >= 1 && media.Episode <= xyLastEpisode && rePokemon.Test(media.Title) {
		xy := "XYZ"
		if media.Episode <= xyFirstPartEnd {
			xy = "XY"
		} else if media.Episode <= xySecondPartEnd {
			xy = "XY Kalos Quest"
		}
		eraName = media.Title + ": " + xy
		seasonLabel = ""
	}
	return eraName, seasonLabel
}

// episodeTitle picks the episode's title: the catalog's when the file's title is only the first part of it ("Title
// Part 2" for "Title"), else the file's own, else the catalog's.
func episodeTitle(media *Media, ep *ArtEpisode) string {
	continued := false
	if media.EpTitleBase != "" && ep != nil && ep.Title != "" {
		nt, nb := normKey(ep.Title), normKey(media.EpTitleBase)
		suffix := ""
		if strings.HasPrefix(nt, nb) {
			suffix = nt[len(nb):]
		}
		continued = rePartSuffix.Test(suffix)
	}
	epTitle := ""
	switch {
	case continued:
		epTitle = ep.Title
	case media.EpTitle != "":
		epTitle = media.EpTitle
	case ep != nil:
		epTitle = ep.Title
	}
	return epTitle
}

// movieDetails is the first text line of a film: its year (the file's, else the catalog's) and the genres.
func (c *lineCtx) movieDetails() string {
	return joinNonEmpty(" · ", filmYear(c.media, c.art), c.genres)
}

// filmYear is a film's year: the file's, else the catalog's ("" when neither has one).
func filmYear(media *Media, art *Art) string {
	switch {
	case truthy(media.Year):
		return itoa(media.Year)
	case art != nil && art.Type == MediaMovie && truthy(art.Year):
		return itoa(art.Year)
	}
	return ""
}

// badgeEpisode is the episode number Discord's badge shows: the folder's count, else the number inside a split
// catalog entry, else the file's (NA without one).
func badgeEpisode(media *Media, art *Art) int {
	if media.Episode == NA {
		return NA
	}
	switch {
	case truthy(media.BadgeEpisode):
		return media.BadgeEpisode
	case art != nil && art.Split && truthy(art.EpInEntry):
		return art.EpInEntry
	}
	return media.Episode
}
