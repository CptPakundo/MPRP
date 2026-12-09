package artwork

import "github.com/CptPakundo/MPRP/internal/core"

// Limits inside the providers' requests shared by more than one catalog.
const (
	// animeSearchLimit is how many entries a Kitsu or Jikan anime search asks for.
	animeSearchLimit = 15
	// minutesPerHour turns the hours of a runtime into minutes.
	minutesPerHour = 60
	// ratingScale rounds a rating to one decimal (x10, round, /10); percentPerPoint turns a score out of 100 into one out of 10.
	ratingScale     = 10
	percentPerPoint = 10
	// yearDigits is how many leading characters of a release date make up its year.
	yearDigits = 4
	// episodeNumberWidth is the width an episode number is zero-padded to in Bulbapedia's episode codes.
	episodeNumberWidth = 3
	// needWordsNoYear and needWordsWithYear are how many words a tail needs to be searched on its own (fewer when the media has a year).
	needWordsNoYear   = 4
	needWordsWithYear = 3
)

func yearOf(v any) int {
	if !truthy(v) {
		return 0
	}
	n, ok := core.ParseIntPrefix(u16head(str(v), yearDigits))
	if !ok {
		return 0
	}
	return n
}

func u16head(s string, n int) string { return core.U16Slice(s, 0, n) }

func nonEmptyTitles(vals ...any) []string {
	var out []string
	for _, v := range vals {
		if truthy(v) {
			out = append(out, str(v))
		}
	}
	return out
}

func optPositive(v any) int {
	if f, ok := numOK(v); ok && f > 0 {
		return int(f)
	}
	return 0
}

func yearNum(v any) int {
	if f, ok := numOK(v); ok && f != 0 {
		return int(f)
	}
	return 0
}

// wrongKind reports a catalog entry of the other kind than the one searched for (movie against series).
func wrongKind(typ core.MediaKind, isMovie bool) bool { return (typ == core.MediaMovie) != isMovie }

func firstTruthy(vs ...any) any {
	for _, v := range vs {
		if truthy(v) {
			return v
		}
	}
	if len(vs) > 0 {
		return vs[len(vs)-1]
	}
	return nil
}

func truthy2(n int) bool { return n != core.NA && n != 0 }

func firstRune(s string) string {
	for _, r := range s {
		return string(r)
	}
	return ""
}
