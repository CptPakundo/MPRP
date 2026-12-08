// Picking the episode of a list: matching a season and number, or a title, to an episode.

package artwork

import (
	"math"
	"sort"

	"github.com/CptPakundo/MPRP/internal/core"
)

var reGenericEp = re(`^(?:episode|ep\.?|folge|épisode|capítulo|capitulo)\s*#?\s*\d+(?:\.\d+)?$|^#?\d+$|^tb[ad]$`, "i")

func usable(n string) bool { return n != "" && !reGenericEp.Test(core.Trim(n)) }

// EpItem is one entry of a show's episode list.
type EpItem struct {
	Season, Number float64 // NaN = missing
	Name           string
	Entry          bool
}

type pickOpts struct {
	split     bool
	seasonNo  int // NA
	codeBlock bool
}

type picked struct {
	e        EpItem
	absolute bool
}

func epSeasonIs(x EpItem, s int) bool { return x.Season == float64(s) }

// pickEpisode selects the episode `media` names from a list of regular episodes.
func pickEpisode(list []EpItem, media *core.Media, o pickOpts) *picked {
	n := media.Episode
	if n == core.NA || len(list) == 0 {
		return nil
	}
	nf := float64(n)
	if o.codeBlock && media.Season != core.NA {
		return pickInCodeBlock(list, media, n)
	}
	seasons, allEntry := listSeasons(list)
	// A catalog entry that is one season of a franchise ("<Franchise> Part 2") must not borrow a multi-season show's season 1.
	if o.split && len(seasons) > 1 && media.Season != 1 && !allEntry {
		return nil
	}
	s := o.seasonNo
	if o.split {
		s = 1
	} else if media.Season != core.NA {
		s = media.Season
	}
	if s != core.NA {
		for _, x := range list {
			if epSeasonIs(x, s) && x.Number == nf {
				return &picked{x, false}
			}
		}
		if o.split && len(seasons) == 1 {
			for _, x := range list {
				if x.Number == nf {
					return &picked{x, false}
				}
			}
		}
		return nil
	}
	if len(seasons) == 1 {
		for _, x := range list {
			if x.Number == nf {
				return &picked{x, false}
			}
		}
		return nil
	}
	// Several seasons and the filename names none: assume absolute numbering ("Show - 30").
	return pickAbsolute(list, n)
}

// pickInCodeBlock counts the episodes of the file's season and the seasons before it: a code-block entry numbers
// them as one run.
func pickInCodeBlock(list []EpItem, media *core.Media, n int) *picked {
	count := func(sn int) int {
		c := 0
		for _, x := range list {
			if epSeasonIs(x, sn) {
				c++
			}
		}
		return c
	}
	here := count(media.Season)
	off := 0
	for k := 0; media.Season-k >= 1; k++ {
		rel := n - off
		if rel >= 1 && rel <= here {
			for _, x := range list {
				if epSeasonIs(x, media.Season) && x.Number == float64(rel) {
					return &picked{x, false}
				}
			}
			return nil
		}
		prev := count(media.Season - k - 1)
		if prev == 0 {
			break
		}
		off += prev
	}
	return nil
}

// listSeasons is the list's season numbers in order, and whether every item is a catalog entry.
func listSeasons(list []EpItem) ([]float64, bool) {
	var seasons []float64
	seen := map[float64]bool{}
	allEntry := true
	for _, x := range list {
		if !seen[x.Season] {
			seen[x.Season] = true
			seasons = append(seasons, x.Season)
		}
		if !x.Entry {
			allEntry = false
		}
	}
	sort.SliceStable(seasons, func(i, j int) bool { return seasons[i] < seasons[j] })
	return seasons, allEntry
}

// pickAbsolute takes the n-th episode of the whole list in season and number order.
func pickAbsolute(list []EpItem, n int) *picked {
	sorted := append([]EpItem(nil), list...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if d := a.Season - b.Season; d != 0 && !math.IsNaN(d) {
			return d < 0
		}
		d := a.Number - b.Number
		return d < 0 && !math.IsNaN(d)
	})
	if n >= 1 && n-1 < len(sorted) {
		return &picked{sorted[n-1], true}
	}
	return nil
}
