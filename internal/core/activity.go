package core

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/CptPakundo/MPRP/internal/jsre"
)

// ---- Discord wire format -------------------------------------------------------------

// Discord's limits for what a status holds. Lengths of text count UTF-16 units; the others count bytes.
const (
	maxTextLen   = 128 // a text line (a longer one is cut)
	clippedKeep  = 125 // a cut line keeps this many units and gets "..." (together maxTextLen)
	minTextLen   = 2   // a text line needs at least this many characters
	maxLabelLen  = 32  // a button's label
	maxButtonURL = 512 // a button's address
	maxLinkURL   = 256 // an address in a link field
	maxPosterURL = 300 // the cover's address: over it Discord refuses the whole status
	maxBarWidth  = 40  // the text progress bar's width: more would overflow maxTextLen
)

// The activity types Discord numbers (type 0, Playing, is its default and left out).
const (
	activityListening = 2
	activityWatching  = 3
)

// The values of status_display_type: which text the member list shows under the name.
const (
	statusDisplayName    = 0 // the activity's name
	statusDisplayDetails = 2 // the details line
)

// How alike two names must be to count as the same (see chooseTitle and bigramSim).
const (
	bigramContainedMin   = 6    // a name that holds the other, at least this long, scores bigramContainedScore
	bigramContainedScore = 0.99 // the score of such a name
	nearMinLen           = 12   // names this long and at most nearMaxLenDiff apart in length and nearMaxEdits in spelling are the same
	nearMaxLenDiff       = 1
	nearMaxEdits         = 1
	longerMinLen         = 4 // a movie title this long that starts the catalog name is the same
	wrappedMinLen        = 8 // a catalog name this long inside the title (a movie title with more around it) is the same
)

// One franchise's episodes that carry the code prefix "XY" are named by their part: the last episode of the first
// part (xyFirstPartEnd), of the second (xySecondPartEnd) and of the whole run (xyLastEpisode).
const (
	xyCodePrefix    = "XY"
	xyFirstPartEnd  = 49
	xySecondPartEnd = 93
	xyLastEpisode   = 140
)

// The checks of whether the position moved on its own (see NeedsUpdate): a speed within rateSlack of 1x is shown as normal;
// the position of a playing file may be off by playSkewMs (times the speed), a paused one by pauseSkewMs.
const (
	rateSlack   = 0.001
	playSkewMs  = 3000
	pauseSkewMs = 1000
)

// Unit conversions: MsPerSecond is exported for the readers, which turn a player's seconds into milliseconds.
const (
	MsPerSecond      = 1000
	secondsPerMinute = 60
	secondsPerHour   = 60 * secondsPerMinute
)

type Timestamps struct {
	Start int64 `json:"start,omitempty"`
	End   int64 `json:"end,omitempty"`
}

type Assets struct {
	LargeImage string `json:"large_image,omitempty"`
	LargeText  string `json:"large_text,omitempty"`
	LargeURL   string `json:"large_url,omitempty"` // opened when the large image is clicked
	SmallImage string `json:"small_image,omitempty"`
	SmallText  string `json:"small_text,omitempty"`
	SmallURL   string `json:"small_url,omitempty"` // opened when the small image (the player's logo) is clicked
}

type Button struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// Activity is Discord's activity payload (snake_case).
type Activity struct {
	Instance          bool        `json:"instance"`
	Type              int         `json:"type,omitempty"`
	Name              string      `json:"name,omitempty"`
	StatusDisplayType *int        `json:"status_display_type,omitempty"`
	Details           string      `json:"details,omitempty"`
	DetailsURL        string      `json:"details_url,omitempty"` // opened when the details line is clicked
	State             string      `json:"state,omitempty"`
	StateURL          string      `json:"state_url,omitempty"` // opened when the state line is clicked
	Timestamps        *Timestamps `json:"timestamps,omitempty"`
	Assets            *Assets     `json:"assets,omitempty"`
	Buttons           []Button    `json:"buttons,omitempty"`
}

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

// BuildActivity builds the activity in Discord's wire format, or nil if there is nothing to show. media may be nil
// (it is then parsed from the file name); art may be nil. It only orchestrates: the title, the info line, the two
// text lines, the state and the images are each built by a function of their own below.
func BuildActivity(info *Info, cfg *Config, now int64, media *Media, art *Art) *Activity {
	if info == nil || info.File == "" || (info.State != StatePaused && info.State != StatePlaying) {
		return nil
	}
	if media == nil {
		media = ParseMedia(info.File, cfg, info.Dir)
	}
	// "02. Show Name": a list number. When the catalog says it's a series, that number is the episode.
	if art != nil && art.Type == "series" && !media.IsEpisode && media.Index != NA {
		cp := *media
		cp.IsEpisode = true
		cp.Episode = media.Index
		cp.Parts = []string{"E" + pad2n(media.Index)}
		cp.Label = "E" + pad2n(media.Index)
		media = &cp
	}
	// "Sample Show - Special 03" found as Sample Show's special: shown as S00E03 of the show.
	specialLabel := "" // the file's own words ("OVA 3"), shown instead of "Season 0, Episode 3"
	if art != nil && art.Special && art.Type == "series" {
		if sp := NamedSpecial(media); sp != nil {
			media, specialLabel = sp, sp.Label
		}
	}

	// StreamTitle: Discord labels a screen share with the streamer's Playing activity (its name), and with no other
	// kind. So the stream form is "Playing <title>", laid out like the Playing style with the title as the name. It is
	// built for "always"; the engine turns "auto" into "always" while Discord shares the screen, and into "off" else.
	stream := cfg.StreamTitle == "always"
	watching := cfg.ActivityType != "playing" && !stream
	titleInName := (watching && cfg.TitleAsName) || stream
	title := chooseTitle(media, cfg, art)

	a := &Activity{Instance: false}

	if watching {
		a.Type = activityWatching
		zero, two := statusDisplayName, statusDisplayDetails
		if titleInName {
			a.Name = clip(title)
			a.StatusDisplayType = &zero
		} else {
			a.StatusDisplayType = &two
		}
	} else if titleInName {
		a.Name = clip(title) // type 0 (Playing) is Discord's default and is left out, as in the Playing style
	}

	genres, infoLine := infoParts(media, cfg, art)
	effSeason := effectiveSeason(media, art)

	details := ""
	seasonLine := ""
	if titleInName {
		if media.IsEpisode {
			var eraName string
			details, seasonLine, eraName = episodeDetails(media, cfg, art, title, effSeason, specialLabel, watching)
			if eraName != "" {
				a.Name = clip(eraName)
			}
		} else {
			details = movieDetails(media, art, genres)
			if stream && infoLine != "" {
				// the stream form keeps its second line for where the video is: the rating and director join the first
				details, infoLine = joinNonEmpty(" · ", details, infoLine), ""
			}
		}
	} else {
		details = media.Display
	}
	// Text lines other than Standard: the two lines (and a film's cover text) come from their layout. Not in the
	// stream form, which keeps its own layout, nor without the title in the name.
	var lines *lineSet
	var vals map[string]string
	if titleInName && !stream {
		if lines = linesFor(cfg, media.IsEpisode); lines != nil {
			vals = lineValues(info, media, cfg, art, title, effSeason)
			details = Expand(lines.details, vals)
			seasonLine, infoLine = Expand(lines.state, vals), ""
		}
	}
	if details != "" {
		a.Details = clip(details)
	}

	if stream {
		seasonLine = joinNonEmpty(" · ", StreamProgress(info, cfg), seasonLine)
	}
	a.State, a.Timestamps = stateAndTimes(info, cfg, now, watching, titleInName, seasonLine, infoLine)
	a.Assets = buildAssets(media, cfg, art, title, watching, effSeason, specialLabel)
	if lines != nil && lines.cover != "" && a.Assets != nil && !media.IsEpisode && cfg.ShowArtwork && art != nil && a.Assets.LargeImage == art.Poster && art.Poster != "" {
		if t := Expand(lines.cover, vals); t != "" {
			a.Assets.LargeText = clip(t)
		}
	}

	if u, site := TitleLink(cfg, art); u != "" && buttonURL(u) {
		a.Buttons = []Button{{Label: viewOn(site), URL: u}}
	}
	return a
}

// chooseTitle is the title the activity is built around: the file's title, spelled the way the catalog spells it
// (CatalogTitle), then for anime the English or romaji title the user prefers (AnimeTitles).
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
	longer := !media.IsEpisode && art.Type == "movie" && u16len(kt) >= longerMinLen && strings.HasPrefix(kn, kt)
	season := ""
	if media.IsEpisode && art.Split && !same && strings.HasPrefix(kn, kt) {
		if reSeasonPunc.Test(art.Name) || art.SeasonName == "" || kn != normKey(title+art.SeasonName) {
			season = art.Name
		} else {
			season = title + ": " + art.SeasonName
		}
	}
	numbered := media.IndexTitle != "" && kn == normKey(media.IndexTitle)
	wrapped := !media.IsEpisode && art.Type == "movie" && u16len(kn) >= wrappedMinLen && u16len(kt) > u16len(kn) && strings.HasSuffix(kt, kn)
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
	if art == nil || art.Alt == nil || cfg.AnimeTitles == "file" {
		return title
	}
	english, romaji := art.Alt.English, art.Alt.Romaji
	pick := ""
	switch {
	case cfg.AnimeTitles == "english":
		pick = firstNonEmpty(english, romaji)
	case cfg.AnimeTitles == "romaji":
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
func episodeDetails(media *Media, cfg *Config, art *Art, title string, effSeason int, specialLabel string, watching bool) (details, seasonLine, eraName string) {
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
	eraName := ""
	var em *jsre.Match
	if art != nil && art.SeasonName != "" && rePokemon.Test(title) {
		em = reGenre.Exec(art.SeasonName)
	}
	seasonLabel := ""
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
	return epParts{label: label, epTitle: epTitle, seasonName: sn, eraName: eraName}
}

// movieDetails is the first text line of a film: its year (the file's, else the catalog's) and the genres.
func movieDetails(media *Media, art *Art, genres string) string {
	return joinNonEmpty(" · ", filmYear(media, art), genres)
}

// filmYear is a film's year: the file's, else the catalog's ("" when neither has one).
func filmYear(media *Media, art *Art) string {
	switch {
	case truthy(media.Year):
		return itoa(media.Year)
	case art != nil && art.Type == "movie" && truthy(art.Year):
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

// StreamProgress is where the video is, for the stream form while it plays: a text progress bar, the length and a
// speed other than 1x ("▰▰▰▱▱▱▱▱▱▱▱▱ of 1:52:10 · 1.5×"). Discord gives a Playing status no progress bar of its own, only
// the running clock, so the engine sends the status again whenever the bar fills another cell. "" while paused (the
// pause line has the bar), without a length, or with textProgressBar off.
func StreamProgress(info *Info, cfg *Config) string {
	if info == nil || info.State != StatePlaying || !(info.Duration > 0) || !cfg.TextProgressBar {
		return ""
	}
	s := joinNonEmpty(" of ", ProgressBar(info.Position, info.Duration, cfg.ProgressWidth), fmtTime(info.Duration))
	if r := info.Rate; r > 0 && math.Abs(r-1) > rateSlack {
		s += " · " + strconv.FormatFloat(r, 'f', -1, 64) + "×"
	}
	return s
}

// stateAndTimes is the second text line and the timestamps: while playing the season and info lines (or "Playing")
// with the progress bar's start and end, while paused the position (and no timestamps).
func stateAndTimes(info *Info, cfg *Config, now int64, watching, titleInName bool, seasonLine, infoLine string) (state string, ts *Timestamps) {
	if info.State == StatePlaying {
		rate := info.Rate
		if !(rate > 0) {
			rate = 1
		}
		if !titleInName {
			state = "Playing"
		} else if seasonLine != "" || infoLine != "" {
			state = clip(joinNonEmpty(" · ", seasonLine, infoLine))
		}
		start := int64(jsRound(float64(now) - float64(info.Position)/rate))
		end := int64(jsRound(float64(now) + math.Max(0, float64(info.Duration-info.Position))/rate))
		switch {
		case watching && info.Duration > 0:
			ts = &Timestamps{Start: start, End: end}
		case !watching && cfg.ShowRemainingTime && info.Duration > 0:
			ts = &Timestamps{End: end}
		default:
			ts = &Timestamps{Start: start}
		}
		return state, ts
	}
	clock := fmtTime(info.Position)
	if info.Duration > 0 {
		clock = fmtTime(info.Position) + " / " + fmtTime(info.Duration)
	}
	bar := ""
	if cfg.TextProgressBar {
		bar = ProgressBar(info.Position, info.Duration, cfg.ProgressWidth)
	}
	if bar != "" {
		return "⏸ " + bar + " " + clock, nil
	}
	return "Paused at " + clock, nil
}

// buildAssets is the cover and the small corner icon with their hover texts; nil when there is no image to show. A cover
// address over 300 characters is left out: Discord refuses the whole status for it.
func buildAssets(media *Media, cfg *Config, art *Art, title string, watching bool, effSeason int, specialLabel string) *Assets {
	poster := ""
	if cfg.ShowArtwork && art != nil && art.Poster != "" && len(art.Poster) <= maxPosterURL {
		poster = art.Poster
	}
	assets := &Assets{}
	if poster != "" {
		assets.LargeImage = poster
		if cfg.SmallImageKey != "" {
			assets.SmallImage = cfg.SmallImageKey
			assets.SmallText = clipText(cfg.AppName)
		}
	} else if cfg.LargeImageKey != "" {
		assets.LargeImage = cfg.LargeImageKey
	}
	if assets.LargeImage == "" {
		return nil
	}
	if watching && effSeason != NA && media.Episode != NA {
		assets.LargeText = "Season " + itoa(effSeason) + ", Episode " + itoa(badgeEpisode(media, art))
		if specialLabel != "" {
			assets.LargeText = specialLabel
		}
	} else if poster != "" {
		yr := NA
		if !media.IsEpisode {
			if truthy(media.Year) {
				yr = media.Year
			} else if art != nil && art.Type == "movie" && truthy(art.Year) {
				yr = art.Year
			}
		}
		if yr != NA {
			assets.LargeText = clip(title + " (" + itoa(yr) + ")")
		} else {
			assets.LargeText = clip(title)
		}
	} else {
		assets.LargeText = clip(cfg.AppName)
	}
	return assets
}

// AddLinks makes the two text lines and the cover open the title's catalog page, the page the "View on ..." button
// opens, adds a second button for another page of the title (SecondLink) and makes the player's logo open the
// player's site, all under the same switch as that button. It is kept apart from BuildActivity, whose output the
// recorded golden data pins.
func AddLinks(a *Activity, cfg *Config, art *Art) {
	if a == nil || !cfg.LinkButton {
		return
	}
	if a.Assets != nil {
		if site := PlayerSite(a.Assets.SmallImage); site != "" {
			a.Assets.SmallURL = site
		}
	}
	if len(a.Buttons) == 1 {
		if u2, site := SecondLink(cfg, art); u2 != "" {
			a.Buttons = append(a.Buttons, Button{Label: viewOn(site), URL: u2})
		}
	}
	u, _ := TitleLink(cfg, art)
	if !linkable(u) {
		return
	}
	if a.Details != "" {
		a.DetailsURL = u
	}
	if a.State != "" {
		a.StateURL = u
	}
	if a.Assets != nil && art.Poster != "" && a.Assets.LargeImage == art.Poster {
		a.Assets.LargeURL = u
	}
}

// TitleLink is the page the link button and the clickable lines open, and the site's name for the button: the
// title's Letterboxd page when letterboxdLink is on and it has one, else the catalog page. "" when linkButton is off.
func TitleLink(cfg *Config, art *Art) (url, site string) {
	if !cfg.LinkButton || art == nil {
		return "", ""
	}
	if cfg.LetterboxdLink && buttonURL(art.Letterboxd) {
		return art.Letterboxd, "Letterboxd"
	}
	return art.URL, firstNonEmpty(art.URLLabel, "IMDb")
}

// SecondLink is the page for the second button (Discord shows two): the catalog page when the first is Letterboxd,
// else the title's IMDb, TVmaze or TMDB page when it has one the first does not already open. "" when there is
// none, or when linkButton is off.
func SecondLink(cfg *Config, art *Art) (url, site string) {
	first, _ := TitleLink(cfg, art)
	if first == "" {
		return "", ""
	}
	type page struct{ url, site string }
	var pages []page
	if first != art.URL {
		pages = append(pages, page{art.URL, firstNonEmpty(art.URLLabel, "IMDb")}) // the first is Letterboxd
	}
	imdb := reImdbTitle.FindStringSubmatch(art.URL)
	if art.IDs != nil && reImdbID.MatchString(art.IDs.Imdb) {
		imdb = []string{"", art.IDs.Imdb}
	}
	if imdb != nil {
		pages = append(pages, page{"https://www.imdb.com/title/" + imdb[1] + "/", "IMDb"})
	}
	if art.IDs != nil && art.IDs.Tvmaze != "" && reDigits.MatchString(art.IDs.Tvmaze) {
		pages = append(pages, page{"https://www.tvmaze.com/shows/" + art.IDs.Tvmaze, "TVmaze"})
	}
	if art.IDs != nil && art.IDs.Tmdb != "" && reDigits.MatchString(art.IDs.Tmdb) && art.Type == "series" {
		pages = append(pages, page{"https://www.themoviedb.org/tv/" + art.IDs.Tmdb, "TMDB"})
	}
	for _, p := range pages {
		if buttonURL(p.url) && !samePage(p.url, first) {
			return p.url, p.site
		}
	}
	return "", ""
}

var (
	reImdbTitle = regexp.MustCompile(`imdb\.com/title/(tt\d+)`)
	reImdbID    = regexp.MustCompile(`^tt\d+$`)
	reDigits    = regexp.MustCompile(`^\d+$`)
)

// samePage reports whether two addresses open the same page (they differ at most in a trailing slash).
func samePage(a, b string) bool { return strings.TrimSuffix(a, "/") == strings.TrimSuffix(b, "/") }

// viewOn is a button's label, clipped to Discord's 32 characters.
func viewOn(site string) string {
	lbl := "View on " + site
	if u16len(lbl) > maxLabelLen {
		lbl = u16slice(lbl, 0, maxLabelLen)
	}
	return lbl
}

// buttonURL is an http(s) address Discord accepts for a button (at most 512 characters).
func buttonURL(u string) bool {
	return len(u) <= maxButtonURL && (strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://"))
}

// linkable is an http(s) address short enough for Discord's link fields.
func linkable(u string) bool {
	return len(u) <= maxLinkURL && (strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://"))
}

// HasLinks reports whether a text line, the cover or the logo is a link.
func HasLinks(a *Activity) bool {
	return a != nil && (a.DetailsURL != "" || a.StateURL != "" || (a.Assets != nil && (a.Assets.LargeURL != "" || a.Assets.SmallURL != "")))
}

// WithoutLinks is a copy of a whose text lines, cover and logo are not links (for a Discord that refuses them).
func WithoutLinks(a *Activity) *Activity {
	if a == nil {
		return nil
	}
	c := *a
	c.DetailsURL = ""
	c.StateURL = ""
	if a.Assets != nil {
		as := *a.Assets
		as.LargeURL, as.SmallURL = "", ""
		c.Assets = &as
	}
	return &c
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// LegacyActivity is the plain activity (no type/name/buttons) used if Discord rejects the extended one.
func LegacyActivity(a *Activity, cfg *Config) *Activity {
	details := joinNonEmpty(" · ", a.Name, a.Details)
	if u16len(details) > maxTextLen {
		details = u16slice(details, 0, clippedKeep) + "..."
	}
	out := &Activity{Instance: false, Details: details, State: a.State}
	if a.Timestamps != nil {
		if a.Timestamps.Start != 0 {
			out.Timestamps = &Timestamps{Start: a.Timestamps.Start}
		} else {
			t := *a.Timestamps
			out.Timestamps = &t
		}
	}
	if cfg.LargeImageKey != "" {
		out.Assets = &Assets{LargeImage: cfg.LargeImageKey, LargeText: clipText(cfg.AppName)}
	}
	return out
}

// Prev is what NeedsUpdate remembers about the last presence sent.
type Prev struct {
	File     string
	Dir      string
	State    int
	Position int
	Rate     float64
	At       int64
	Duration int
}

// NeedsUpdate decides whether Discord needs a fresh update; it returns the (possibly new) remembered state.
func NeedsUpdate(prev *Prev, info *Info, now int64) (bool, *Prev) {
	rate := info.Rate
	if !(rate > 0) {
		rate = 1
	}
	dir := strings.Join(info.Dir, "/")
	next := &Prev{File: info.File, Dir: dir, State: info.State, Position: info.Position, Rate: rate, At: now, Duration: info.Duration}
	if prev == nil || prev.File != info.File || prev.Dir != dir || prev.State != info.State || prev.Rate != rate || (prev.Duration > 0) != (info.Duration > 0) {
		return true, next
	}
	if info.State == StatePlaying {
		expected := float64(prev.Position) + float64(now-prev.At)*rate
		if math.Abs(float64(info.Position)-expected) > playSkewMs*rate {
			return true, next
		}
		return false, prev
	}
	if abs(info.Position-prev.Position) >= pauseSkewMs {
		return true, next
	}
	return false, prev
}
