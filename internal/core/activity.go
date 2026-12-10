package core

import (
	"math"
	"regexp"
	"strconv"
	"strings"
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
	media = listNumberAsEpisode(media, art)
	// "Sample Show - Special 03" found as Sample Show's special: shown as S00E03 of the show.
	specialLabel := "" // the file's own words ("OVA 3"), shown instead of "Season 0, Episode 3"
	if art != nil && art.Special && art.Type == MediaSeries {
		if sp := NamedSpecial(media); sp != nil {
			media, specialLabel = sp, sp.Label
		}
	}

	// StreamTitle: Discord labels a screen share with the streamer's Playing activity (its name), and with no other
	// kind. So the stream form is "Playing <title>", laid out like the Playing style with the title as the name. It is
	// built for "always"; the engine turns "auto" into "always" while Discord shares the screen, and into "off" else.
	stream := cfg.StreamTitle == StreamAlways
	watching := cfg.ActivityType != ActivityPlaying && !stream
	titleInName := (watching && cfg.TitleAsName) || stream
	title := chooseTitle(media, cfg, art)

	a := &Activity{Instance: false}
	setTypeAndName(a, watching, titleInName, title)

	genres, infoLine := infoParts(media, cfg, art)
	lc := &lineCtx{
		info: info, media: media, cfg: cfg, art: art, title: title, effSeason: effectiveSeason(media, art),
		specialLabel: specialLabel, genres: genres, infoLine: infoLine, watching: watching, titleInName: titleInName, stream: stream,
	}

	details, seasonLine, infoLine, eraName := lc.standardLines()
	if eraName != "" {
		a.Name = clip(eraName)
	}
	// Text lines other than Standard: the two lines (and a film's cover text) come from their layout. Not in the
	// stream form, which keeps its own layout, nor without the title in the name.
	var lines *lineSet
	var vals map[string]string
	if titleInName && !stream {
		if lines = linesFor(cfg, media.IsEpisode); lines != nil {
			vals = lc.lineValues()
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
	a.State, a.Timestamps = lc.stateAndTimes(now, seasonLine, infoLine)
	a.Assets = lc.buildAssets()
	lc.setCoverText(a, lines, vals)

	if u, site := TitleLink(cfg, art); u != "" && buttonURL(u) {
		a.Buttons = []Button{{Label: viewOn(site), URL: u}}
	}
	return a
}

// listNumberAsEpisode: "02. Show Name" has a list number. When the catalog says it's a series, that number is the
// episode.
func listNumberAsEpisode(media *Media, art *Art) *Media {
	if art != nil && art.Type == MediaSeries && !media.IsEpisode && media.Index != NA {
		cp := *media
		cp.IsEpisode = true
		cp.Episode = media.Index
		cp.Parts = []string{"E" + pad2n(media.Index)}
		cp.Label = "E" + pad2n(media.Index)
		media = &cp
	}
	return media
}

// setTypeAndName sets what kind of activity it is ("Watching") and, when the title is its name, the name.
func setTypeAndName(a *Activity, watching, titleInName bool, title string) {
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
}

// lineCtx is what BuildActivity has worked out for one status and the functions that build its lines and images share:
// the player's state, the media, the settings, the catalog entry, the chosen title, the season to show, the special's
// own label, the genres and info line, and the three layout switches (the type "Watching", the title in the name, the
// stream form). It is built once; a value that differs per call stays a parameter.
type lineCtx struct {
	info         *Info
	media        *Media
	cfg          *Config
	art          *Art
	title        string
	effSeason    int
	specialLabel string
	genres       string
	infoLine     string
	watching     bool
	titleInName  bool
	stream       bool
}

// standardLines is the Standard layout of the first two text lines: the details line, the season line, the info line
// that is left for the state, and the era name that replaces the activity's name for a series that has eras.
func (c *lineCtx) standardLines() (details, seasonLine, info, eraName string) {
	infoLine := c.infoLine
	if !c.titleInName {
		return c.media.Display, "", infoLine, ""
	}
	if c.media.IsEpisode {
		details, seasonLine, eraName = c.episodeDetails()
		return details, seasonLine, infoLine, eraName
	}
	details = c.movieDetails()
	if c.stream && infoLine != "" {
		// the stream form keeps its second line for where the video is: the rating and director join the first
		details, infoLine = joinNonEmpty(" · ", details, infoLine), ""
	}
	return details, "", infoLine, ""
}

// setCoverText gives a film's poster the cover text of a custom layout.
func (c *lineCtx) setCoverText(a *Activity, lines *lineSet, vals map[string]string) {
	art := c.art
	if lines != nil && lines.cover != "" && a.Assets != nil && !c.media.IsEpisode && c.cfg.ShowArtwork && art != nil && a.Assets.LargeImage == art.Poster && art.Poster != "" {
		if t := Expand(lines.cover, vals); t != "" {
			a.Assets.LargeText = clip(t)
		}
	}
}

// chooseTitle is the title the activity is built around: the file's title, spelled the way the catalog spells it
// (CatalogTitle), then for anime the English or romaji title the user prefers (AnimeTitles).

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
func (c *lineCtx) stateAndTimes(now int64, seasonLine, infoLine string) (state string, ts *Timestamps) {
	info, cfg, watching, titleInName := c.info, c.cfg, c.watching, c.titleInName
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
func (c *lineCtx) buildAssets() *Assets {
	media, cfg, art, title, watching, effSeason, specialLabel := c.media, c.cfg, c.art, c.title, c.watching, c.effSeason, c.specialLabel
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
			} else if art != nil && art.Type == MediaMovie && truthy(art.Year) {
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
	Song     Song // a new song on the same address (radio) is a change
}

// NeedsUpdate decides whether Discord needs a fresh update; it returns the (possibly new) remembered state.
func NeedsUpdate(prev *Prev, info *Info, now int64) (bool, *Prev) {
	rate := info.Rate
	if !(rate > 0) {
		rate = 1
	}
	dir := strings.Join(info.Dir, "/")
	var song Song
	if info.Song != nil {
		song = *info.Song
	}
	next := &Prev{File: info.File, Dir: dir, State: info.State, Position: info.Position, Rate: rate, At: now, Duration: info.Duration, Song: song}
	if prev == nil || prev.File != info.File || prev.Dir != dir || prev.State != info.State || prev.Song != song || prev.Rate != rate || (prev.Duration > 0) != (info.Duration > 0) {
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
	if art.IDs != nil && art.IDs.Tmdb != "" && reDigits.MatchString(art.IDs.Tmdb) && art.Type == MediaSeries {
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

// Preview is how the presence looks on Discord's card, for the settings window. It is built from the activity that
// was actually sent, so it shows what other people see.
type Preview struct {
	Watching   bool   `json:"watching"`  // "Watching <name>" (otherwise "Playing <name>")
	Listening  bool   `json:"listening"` // "Listening to <name>" (music)
	Name       string `json:"name"`
	Details    string `json:"details"`
	State      string `json:"state"`
	LargeImage string `json:"largeImage,omitempty"` // an http(s) address; empty when only an uploaded Discord asset is used
	LargeText  string `json:"largeText,omitempty"`
	SmallImage string `json:"smallImage,omitempty"` // the corner icon (the player's logo), when it is an http(s) address
	SmallText  string `json:"smallText,omitempty"`
	Start      int64  `json:"start,omitempty"` // epoch milliseconds
	End        int64  `json:"end,omitempty"`
	Button     string `json:"button,omitempty"`  // label of the link button
	Button2    string `json:"button2,omitempty"` // label of the second link button
	Linked     bool   `json:"linked,omitempty"`  // the details line and the cover open the catalog page
}

// PreviewOf describes an activity for the window. When an activity carries no name, Discord shows the application's:
// MPRP for the default application, else the configured application name (the best guess for one of the user's own).
func PreviewOf(a *Activity, cfg *Config) *Preview {
	if a == nil {
		return nil
	}
	p := &Preview{Watching: a.Type == activityWatching, Listening: a.Type == activityListening, Name: a.Name, Details: a.Details, State: a.State}
	if p.Name == "" && cfg != nil {
		p.Name = cfg.AppName
		if cfg.ClientID == DefaultClientID {
			p.Name = Name
		}
	}
	if a.Assets != nil {
		if strings.HasPrefix(a.Assets.LargeImage, "http://") || strings.HasPrefix(a.Assets.LargeImage, "https://") {
			p.LargeImage = a.Assets.LargeImage
		}
		if strings.HasPrefix(a.Assets.SmallImage, "http://") || strings.HasPrefix(a.Assets.SmallImage, "https://") {
			p.SmallImage = a.Assets.SmallImage
		}
		p.LargeText, p.SmallText = a.Assets.LargeText, a.Assets.SmallText
	}
	if a.Timestamps != nil {
		p.Start, p.End = a.Timestamps.Start, a.Timestamps.End
	}
	if len(a.Buttons) > 0 {
		p.Button = a.Buttons[0].Label
		if len(a.Buttons) > 1 {
			p.Button2 = a.Buttons[1].Label
		}
	}
	p.Linked = HasLinks(a)
	return p
}
