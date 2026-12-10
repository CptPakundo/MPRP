package core

import "strings"

// Media is what is known about the file that is playing.
type Media struct {
	Title       string
	Year        int // NA when unknown
	Season      int // NA
	Episode     int // NA
	Parts       []string
	EpTitle     string
	EpTitleBase string
	IsEpisode   bool
	AnimeHint   bool
	Code        string // "AB001"
	CodePrefix  string // "AB"
	Label       string
	Display     string
	Ext         string
	Index       int // NA: a leading list number ("02. Show Name")
	IndexTitle  string
	FromFolder  bool
	Anime       bool
	Junk        bool

	// filled in by later stages
	DurationMin  int    // 0 = unknown
	CodeEpisode  int    // NA
	BadgeEpisode int    // NA
	File         string // the file's base name, set by the engine for Fix a match's "only this file" ("" = none)
}

func newMedia() *Media {
	return &Media{Year: NA, Season: NA, Episode: NA, Index: NA, CodeEpisode: NA, BadgeEpisode: NA}
}

func (o *Media) finish() *Media {
	if o.Code != "" {
		o.CodePrefix = strings.ToUpper(reLetters.Exec(o.Code).Str(0)) // "AB001" -> "AB"
	} else {
		o.CodePrefix = ""
	}
	o.Label = strings.Join(o.Parts, " · ") // for the "details" line
	first := o.Title
	if has(o.Year) {
		first += " (" + itoa(o.Year) + ")"
	}
	var disp []string
	if first != "" {
		disp = append(disp, first)
	}
	disp = append(disp, o.Parts...)
	if o.EpTitle != "" {
		disp = append(disp, o.EpTitle)
	}
	o.Display = strings.Join(disp, " - ")
	return o
}

var reLetters = re(`^[A-Za-z]+`, "")

// A filename that starts with an episode marker ("S01E02", "1x02", "Ep03", "Episode 3", "03") has no show name.
var (
	// Two ways to end, each followed by a lookahead (so the text after the marker is not part of the match). A marker
	// with a letter ("S01E02", "1x02", "Ep3", "Episode 3", "Season 1 Episode 2") must not run on into a letter or digit:
	// "S01E02 Title" and "S01E02" yes, "S01E02x" no. A bare number ("03") must be followed by a dash, a resolution,
	// a year or the end: "03 - Title" and "03 1080p" yes, "03 Title" and "03x" no.
	namelessRe  = re(`^\s*(?:(?:S(\d{1,2})\s*E(\d{1,4})|(\d{1,2})x(\d{2,3})|E(?:p|pisode)?[ .]?(\d{1,4})|Episode[ .]?(\d{1,4})|Season[ ._]?(\d{1,2})[ ._,-]*Episode[ ._]?(\d{1,4}))(?:v\d{1,2})?(?=$|[^A-Za-z\d])|(0\d{1,2}|\d{1,2})(?:v\d{1,2})?(?=\s*$|\s+[-–]\s|\s+(?:\d{3,4}p|\d{4}|[248]k|bluray|web|hdtv|x26[45]|h26[45]|hevc)\b))`, "i")
	seasonDirRe = re(`^(?:season|series|saison|staffel|temporada|stagione|s)[ ._-]*(\d{1,2})(?:\b.*)?$`, "i")
	genericDir  = re(`^(?:tv|tv ?shows?|series|shows?|videos?|movies?|films?|anime|downloads?|torrents?|media|new folder|desktop|documents|specials?|extras?|subs?|season ?\d+)$`, "i")
	reDotUnder  = re(`[._]+`, "g")
)

// maxNameLen is the most characters of a name that ParseMedia reads (a file name has at most 255).
const maxNameLen = 1024

// markerLen is how many UTF-16 units of base the first n units of its collapsed form cover (namelessRe is matched on
// the name with every run of dots and underscores turned into one space, so "Ep__05" is one unit longer than its match).
// The match ends on a digit, never inside a run.
func markerLen(base string, n int) int {
	got, used, inRun := 0, 0, false
	for _, r := range base {
		if got >= n {
			break
		}
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		sep := r == '.' || r == '_'
		if !(sep && inRun) {
			got += w // a run counts once: as the one space it became
		}
		inRun = sep
		used += w
	}
	return used
}

var (
	discGenericRe = re(`^(?:bd[ _-]?rom|dvd(?:[ _-]?(?:rom|video))?|blu[ _-]?ray|cd[ _-]?rom|disc|disk|video|untitled|new volume|volume|certificate|backup)[ _-]*\d*$`, "i")
	discPartRe    = re(`^(?:dis[ck]|cd|dvd|bd|d)[ _-]?\d{1,2}$`, "i")
	discSuffixRe  = re(`[ _-]+(?:dis[ck]|d)[ _-]?\d{1,2}$`, "i")
)

// DiscTitle names a Blu-ray or DVD from its folders, nearest first (dirs as dirOf gives them). A disc plays files
// whose names are only numbers: BDMV\STREAM\00062.m2ts, BDMV\PLAYLIST\00800.mpls, VIDEO_TS\VTS_01_1.VOB. Its title is
// the folder that holds BDMV or VIDEO_TS: a rip's folder ("Sample Movie (2020)"), on macOS and Linux the disc's
// mount point (its volume label), or the name the engine read from the disc itself. "Disc 1" folders are passed
// over; a camcorder's AVCHD folders are home videos, not a title. Returns the name, with dots and underscores as
// spaces, and true; or "", false.
func DiscTitle(dirs []string) (string, bool) {
	at := -1
	switch {
	case len(dirs) >= 2 && (strings.EqualFold(dirs[0], "STREAM") || strings.EqualFold(dirs[0], "PLAYLIST")) && strings.EqualFold(dirs[1], "BDMV"):
		at = 2
	case len(dirs) >= 1 && strings.EqualFold(dirs[0], "VIDEO_TS"):
		at = 1
	default:
		return "", false
	}
	for ; at < len(dirs); at++ {
		d := trim(dirs[at])
		if strings.EqualFold(d, "AVCHD") || strings.EqualFold(d, "PRIVATE") {
			return "", false // a camcorder's card or disc
		}
		if !discPartRe.Test(d) {
			break
		}
	}
	if at >= len(dirs) {
		return "", false
	}
	name := trim(reDotUnder.ReplaceStr(discSuffixRe.ReplaceStr(trim(dirs[at]), ""), " "))
	if name == "" || discGenericRe.Test(name) || genericDir.Test(name) {
		return "", false
	}
	return name, true
}

// The capture groups of namelessRe: the ones that hold the episode number, the ones that hold a season ("S01E02",
// "1x02", "Season 1 Episode 2"), and the bare "03" form. (The groups that start with "(?=" are lookaheads: they only look.)
var namelessEpisodeGroups = []int{2, 4, 5, 6, 8, namelessBare}

const (
	namelessSeasonSxE  = 1
	namelessSeasonNxM  = 3
	namelessSeasonLong = 7
	namelessBare       = 10 // group 9 is the lookahead after the others
)

// withFolder prepends the folder's show name to a nameless filename. Returns the new base name and true, or "", false.
func withFolder(base string, dirs []string) (string, bool) {
	m := namelessRe.Exec(reDotUnder.ReplaceStr(base, " "))
	if m == nil || len(dirs) == 0 {
		return "", false
	}
	season := NA
	show := ""
	found := false
	for _, d := range dirs {
		if sd := seasonDirRe.Exec(d); sd != nil {
			if !has(season) {
				season = atoi(sd.Str(1))
			}
			continue
		}
		if genericDir.Test(trim(d)) {
			if has(season) || !found {
				continue
			}
			break
		}
		show = d
		found = true
		break
	}
	if !found || show == "" {
		return "", false
	}
	def := DefaultConfig()
	sm := parseSmart(reDotUnder.ReplaceStr(show, " "), &def) // "Show.Name.2008.1080p.BluRay"
	name := show
	if sm != nil && sm.Title != "" {
		name = sm.Title
	}
	year := ""
	if sm != nil && has(sm.Year) {
		year = " (" + itoa(sm.Year) + ")"
	}
	if name == "" || namelessRe.Test(name) {
		return "", false
	}
	rest := base
	epv, epSet := "", false // the episode number group that took part (the first of them)
	for _, g := range namelessEpisodeGroups {
		if m.Has(g) {
			epv, epSet = m.Str(g), true
			break
		}
	}
	if !m.Has(namelessSeasonSxE) && !m.Has(namelessSeasonNxM) && !m.Has(namelessSeasonLong) && has(season) && epSet {
		rest = "S" + pad2n(season) + "E" + pad2n(atoi(epv)) + u16slice(base, markerLen(base, u16len(m.Str(0))), toEnd) // season comes from "Season 2/"
	}
	dash := ""
	if m.Has(namelessBare) && rest == base {
		dash = " -"
	}
	return name + dash + " " + rest + year, true // "Show - 03" reads as an episode
}

var (
	// A web address in brackets in front of the name, then its dashes and white space, up to the first real character:
	// "[site.com] - Title" yes (the title is not removed), "[Group] Title" no.
	pmBannerA = re(`^\s*\[\s*(?:https?:\/\/)?(?:www\.)?[\w-]+(?:\.[\w-]+)*\.(?:com|net|org|io|me|to|cc|tv|info|mx|ag|lol|cz|ru)\s*\]\s*[-–—:]*\s*(?=\S)`, "i")
	// The same without brackets, then a dash: "www.site.com - Title" yes, "www.site.com Title" no.
	pmBannerB = re(`^\s*(?:https?:\/\/)?www\.[\w-]+(?:\.[\w-]+)*\.[a-z]{2,4}\s*[-–—:]+\s*(?=\S)`, "i")
	// A list number in front of a name; the first letter of the name is only looked at, not removed.
	// "02 - Name" (lead1), "02. Name" and "02) Name" (lead2), "02_Name" (lead3, a leading 0) yes; "02 - 5 Name" no.
	pmLead1     = re(`^\s*(\d{1,3})\s+[-–]\s+(?=\p{L})`, "u")
	pmLead2     = re(`^\s*(\d{1,3})(?:\.\s+|\)\s*)(?=\p{L})`, "u")
	pmLead3     = re(`^\s*(0\d{1,2})[._](?=\p{L})`, "u")
	pmTwoLetter = re(`\p{L}{2}`, "u")
	pmGroup     = re(`^\s*\[([^\]]+)\]`, "")
	pmMovieGrp  = re(`\.(?:com|net|org|mx|to|cc|io|me|tv)\s*$|^\s*www\.|^(?:yts|yify|rarbg|etrg|ettv|eztv|fgt|publichd|tgx|1337x|ion10|galaxyrg|psa|nitro|rartv)\b`, "i")
	pmHexTag    = re(`\[[0-9A-Fa-f]{8}\]`, "")
	pmJunkA     = re(`^(?:img|vid|dsc|dscn|pxl|mvi|mov|vts|video|untitled|sample|new video|clip|screen ?(?:recording|shot)|wa\d|signal|capture)\b[\s_-]*[\d\s_-]*(?:at\b.*)?$`, "i")
	pmJunkB     = re(`^\d{4}[-_.]\d{2}[-_.]\d{2}\b`, "")
	pmJunkC     = re(`^[\d\s._-]+$`, "")
)

// ParseMedia works out what is playing from a filename (and, when useFolderName is on, its folders).
func ParseMedia(file string, cfg *Config, dirs []string) *Media {
	file = capName(file)
	base := file
	ext := ""
	if ext = mediaExt(base); ext != "" {
		base = u16slice(base, 0, u16len(base)-u16len(ext))
	}
	fromFolder := false
	if cfg.UseFolderName && dirs != nil {
		if t, ok := DiscTitle(dirs); ok {
			base = t
			fromFolder = true
		} else if w, ok := withFolder(base, dirs); ok {
			base = w
			fromFolder = true
		}
	}

	// A release-site banner in front of the name: "www.Site.com - Title", "[ www.Site.com ] - Title".
	base = pmBannerB.ReplaceStr(pmBannerA.ReplaceStr(base, ""), "")

	index, base := stripListNumber(base)

	var media *Media
	if cfg.SmartFormat {
		media = parseSmart(base, cfg)
	}
	if media == nil || media.Title == "" {
		name := basicName(base, cfg)
		if name == "" {
			name = file
		}
		media = newMedia()
		media.Title = name
		media.Display = name
	}
	media.Ext = ext
	if media.IsEpisode {
		media.Index = NA
	} else {
		media.Index = index
	}
	if has(media.Index) && media.Title != "" && !strings.HasPrefix(itoa(index), "0") {
		media.IndexTitle = itoa(index) + " " + media.Title
	}
	media.FromFolder = fromFolder
	media.Anime = isAnimeName(media, base, fromFolder)
	// Camera/phone/screen-recording names and bare dates: nothing to look up.
	media.Junk = pmJunkA.Test(media.Title) || pmJunkB.Test(media.Title) || (pmJunkC.Test(media.Title) && !has(media.Year))
	return media
}

// capName cuts a name that is far longer than a file name or a short title (a stream's signed address): several of the
// patterns below look behind at every position, which costs the square of the length.
func capName(file string) string {
	if len(file) > maxNameLen {
		if r := []rune(file); len(r) > maxNameLen {
			file = string(r[:maxNameLen])
		}
	}
	return file
}

// stripListNumber takes a leading list number ("02. Show Name", "03 - Title") off base: it is not part of the name.
// It returns the number (NA when there is none) and the rest of the name.
func stripListNumber(base string) (index int, rest string) {
	index = NA
	// "14. Show Name" could also be a title that starts with a number ("12. Title"): both are searched
	// (see `indexTitle`), the number-less name first.
	lead := pmLead1.Exec(base)
	if lead == nil {
		lead = pmLead2.Exec(base)
	}
	if lead == nil {
		lead = pmLead3.Exec(base)
	}
	if lead != nil && pmTwoLetter.Test(u16slice(base, u16len(lead.Str(0)), toEnd)) {
		index = atoi(lead.Str(1))
		base = u16slice(base, u16len(lead.Str(0)), toEnd)
	}
	return index, base
}

// isAnimeName tells whether a name is fansub style ([Group] ..., [CRC32], "Title - 05", AB001 codes): almost always
// anime.
func isAnimeName(media *Media, base string, fromFolder bool) bool {
	grp := ""
	if g := pmGroup.Exec(base); g != nil {
		grp = g.Str(1)
	}
	movieGroup := grp != "" && pmMovieGrp.Test(grp)
	return (media.AnimeHint && !fromFolder) || (grp != "" && !movieGroup) || pmHexTag.Test(base)
}

// minFolderFiles is how many files of the same code prefix and season FolderEpisode needs.
const minFolderFiles = 5

// FolderEpisode: production-code episodes ("S18 - AB092") count on across seasons, while the season folder holds only
// its own. The position inside the folder is what a season/episode badge should say: AB050 is the 1st file, AB092 the
// 43rd. Needs a reasonably full folder (5+ files with the same code prefix and season) whose lowest code is not 1.
// Returns NA when it does not apply.
func FolderEpisode(media *Media, files []string) int {
	if media == nil || !media.IsEpisode || media.Code == "" || media.CodePrefix == "" || !has(media.Season) || !has(media.Episode) {
		return NA
	}
	def := DefaultConfig()
	def.UseFolderName = false
	var nums []int
	for _, f := range files {
		m := ParseMedia(f, &def, nil)
		if m.IsEpisode && m.CodePrefix == media.CodePrefix && m.Season == media.Season && m.Code != "" && has(m.Episode) {
			nums = append(nums, m.Episode)
		}
	}
	if len(nums) < minFolderFiles {
		return NA
	}
	min := nums[0]
	for _, n := range nums {
		if n < min {
			min = n
		}
	}
	if min > 1 && media.Episode >= min {
		return media.Episode - min + 1
	}
	return NA
}

var nsWords = re(`^(?:[-–]\s*)?(?:specials?|sp|ova|oav|oad|ona)\s*\d{1,3}$`, "i")
var nsTail = re(`^(.*?\p{L}.*?)(?:\s+(?:s|season\s*)\d{1,2})?\s*(?:[-–]\s*)?\b(specials?|sp|ova|oav|oad|ona)\s*0*(\d{1,3})$`, "iu")

// NamedSpecial reads a title such as "Sample Show - Special 03", "Sample Show OVA 2" or "Sample Show - SP2" as the
// show's special (S00E03, looked up in season 0), or returns nil. Its Label keeps the file's own words ("Special 3",
// "OVA 2"): a show that is itself an OVA series numbers its episodes so, and the TV databases' season 0 may not
// agree. The parser keeps such names whole, since AniList lists OVAs as titles of their own.
func NamedSpecial(m *Media) *Media {
	if m == nil || m.IsEpisode {
		return nil
	}
	s := nsTail.Exec(m.Title)
	if s == nil {
		return nil
	}
	n := atoi(s.Str(3))
	show := tidy(s.Str(1))
	if n < 1 || u16len(show) < 2 {
		return nil
	}
	word := strings.ToUpper(s.Str(2))
	if !strings.HasPrefix(word, "O") {
		word = "Special" // Special, Specials, SP
	}
	cp := *m
	cp.Title, cp.IsEpisode, cp.Season, cp.Episode = show, true, 0, n
	cp.Parts = []string{"S00E" + pad2n(n)}
	cp.Label = word + " " + itoa(n)
	cp.Display = show + " - " + cp.Label
	cp.Index, cp.IndexTitle, cp.Year = NA, "", m.Year
	return &cp
}

// CleanName is the cleaned-up display name of a file.
func CleanName(file string, cfg *Config) string {
	media := ParseMedia(file, cfg, nil)
	if cfg.IgnoreFiletype {
		return media.Display
	}
	return media.Display + media.Ext
}

// Year0 is the year, or 0 when unknown (the form the lookup code uses).
func (o *Media) Year0() int {
	if o.Year == NA {
		return 0
	}
	return o.Year
}
