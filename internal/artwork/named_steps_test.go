package artwork

import (
	"reflect"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/core"
)

func variantQueries(vs []variant) []string {
	var out []string
	for _, v := range vs {
		out = append(out, v.query)
	}
	return out
}

// searchVariants gives the queries a title is searched as, in a fixed order: the year-tailed and the leading variants
// first, then the spaced name, the name, the title's other parts, the indexed name and the studio-less name.
func TestSearchVariantsOrder(t *testing.T) {
	m := core.NewMedia()
	m.Title, m.IndexTitle = "Marvel's Sample Franchise Movie 15 - Sample Subtitle Words Here", "15. Sample Name"
	got := variantQueries(searchVariants(m, m.Title))
	want := []string{
		"Marvel's Sample Franchise Movie 15 Sample Subtitle Words Here",
		"Marvel's Sample Franchise Movie 15 - Sample Subtitle Words Here",
		"Marvel's Sample Franchise Sample Subtitle Words Here",
		"Sample Subtitle Words Here",
		"Sample Subtitle Words Here",
		"15. Sample Name",
		"Sample Franchise Movie 15 - Sample Subtitle Words Here",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("variants = %q\nwant      %q", got, want)
	}

	// an indexed, dated title: the subtitle alone leads
	m = core.NewMedia()
	m.Title, m.Year = "Sample Franchise - Movie 15 - Sample Subtitle Words", 2020
	vs := searchVariants(m, m.Title)
	if len(vs) < 2 || !vs[0].first || vs[0].query != "Sample Subtitle Words" || vs[1].query != "Sample Franchise Movie 15 Sample Subtitle Words" {
		t.Errorf("leading variant: %+v", vs)
	}

	// a year at the end of an undated title: the title with that year is asked first
	m = core.NewMedia()
	m.Title = "Sample Show 1964"
	vs = searchVariants(m, m.Title)
	if len(vs) != 2 || vs[0].query != "Sample Show" || vs[0].year != 1964 || vs[1].query != "Sample Show 1964" {
		t.Errorf("year-tailed variant: %+v", vs)
	}
}

// rankedHit waits for the catalogs that rank by popularity only, and gives the hit that came through the ranking.
func TestRankedHit(t *testing.T) {
	a := New(&core.Config{}, Options{})
	media := core.NewMedia()
	media.Title = "Sample Show"
	art := func(via bool) *future {
		return a.async(func() *provResult { return &provResult{hit: &core.Art{Name: "Sample Show", ViaRank: via}} })
	}
	ranked, plain := &Catalog{Label: "R", Ranked: true}, &Catalog{Label: "P"}
	if h := a.rankedHit(media, []*Catalog{plain, ranked}, []*future{art(true), art(false)}); h != nil {
		t.Errorf("a hit of a catalog that does not rank: %+v", h)
	}
	if h := a.rankedHit(media, []*Catalog{plain, ranked}, []*future{art(false), art(true)}); h == nil || !h.ViaRank {
		t.Errorf("the ranked catalog's hit: %+v", h)
	}
	if h := a.rankedHit(media, []*Catalog{ranked}, []*future{art(false)}); h != nil {
		t.Errorf("a ranked hit that did not come through the ranking: %+v", h)
	}
}

// cacheAnswer: a cached cover answers at once, a title known to have found nothing answers nil, anything else goes on.
func TestCacheAnswer(t *testing.T) {
	cfg := core.DefaultConfig()
	cfg.RichInfo, cfg.LetterboxdLink = false, false // nothing is left to add to a cached cover
	a := New(&cfg, Options{})
	media := core.NewMedia()
	media.Title, media.Year = "Sample Movie", 2020
	j := a.newLookupJob(media)
	a.mu.Lock()
	if res, done := j.cacheAnswer(); res != nil || done {
		t.Errorf("empty cache: %+v, %v", res, done)
	}
	a.misses[j.key] = time.Now().Add(time.Minute)
	if res, done := j.cacheAnswer(); res != nil || !done {
		t.Errorf("known miss: %+v, %v", res, done)
	}
	delete(a.misses, j.key)
	art := core.NewArt()
	art.Name, art.Type, art.Source = "Sample Movie", core.MediaMovie, "Test"
	a.put(j.key, &diskEntry{art: art})
	res, done := j.cacheAnswer()
	a.mu.Unlock()
	if res == nil || !done || res.Name != "Sample Movie" {
		t.Errorf("cached cover: %+v, %v", res, done)
	}
}
