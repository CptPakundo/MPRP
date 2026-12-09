package core

import (
	"regexp"
	"strings"
)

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
