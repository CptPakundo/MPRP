package core

import (
	"go/scanner"
	"go/token"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var urlRE = regexp.MustCompile(`https?://[A-Za-z0-9.\-\[\]:]+`)

// notContacted is what a URL in the code may name without being an address the program reaches: examples in help
// texts, this computer and the local network, and document identifiers (XML namespaces, the plist DTD, the exe manifest).
func notContacted(host string) bool {
	h := strings.ToLower(host)
	if i := strings.LastIndex(h, ":"); i > 0 && !strings.HasSuffix(h, "]") {
		h = h[:i]
	}
	switch {
	case !strings.Contains(h, ".") || h == "127.0.0.1" || strings.HasPrefix(h, "["):
		return true // "localhost", a placeholder ("https://user"), an IPv6 literal
	case strings.HasPrefix(h, "192.168.") || strings.HasPrefix(h, "10.") || strings.HasSuffix(h, ".local"):
		return true
	case h == "www.w3.org" || h == "www.apple.com" || h == "schemas.microsoft.com" || strings.HasSuffix(h, ".example") || strings.Contains(h, "example."):
		return true
	}
	return false
}

// urlsIn returns every http(s) address in the string literals of a Go file.
func urlsIn(t *testing.T, path string) []string {
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var s scanner.Scanner
	fset := token.NewFileSet()
	s.Init(fset.AddFile(path, -1, len(src)), src, nil, 0)
	var out []string
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			return out
		}
		if tok != token.STRING {
			continue
		}
		if v, err := strconv.Unquote(lit); err == nil {
			lit = v
		}
		out = append(out, urlRE.FindAllString(lit, -1)...)
	}
}

// Every outside address the code names is in Hosts or Sources, so the list SECURITY.md shows is complete.
func TestEveryHostIsListed(t *testing.T) {
	root := filepath.Join("..", "..")
	found := map[string][]string{}
	add := func(u, where string) {
		p, err := url.Parse(u)
		if err != nil || p.Host == "" || notContacted(p.Host) {
			return
		}
		found[strings.ToLower(p.Host)] = append(found[strings.ToLower(p.Host)], where)
	}
	for _, dir := range []string{"cmd", "internal", "tools"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			if dir == "tools" && !strings.Contains(filepath.ToSlash(path), "tools/mk") {
				return nil // the CI helpers never ship; mkrsrc and mkico write the program's resources
			}
			for _, u := range urlsIn(t, path) {
				add(u, path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	pageFiles, err := filepath.Glob(filepath.Join(root, "internal", "assets", "ui*.js")) // the script is in four files
	if err != nil || len(pageFiles) == 0 {
		t.Fatalf("no page script found (%v)", err)
	}
	for _, p := range append([]string{filepath.Join(root, "internal", "assets", "ui.html"), filepath.Join(root, "internal", "assets", "ui.css")}, pageFiles...) {
		page, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(p)
		for _, u := range urlRE.FindAllString(string(page), -1) {
			add(u, name)
		}
	}
	if len(found) < 10 {
		t.Fatalf("only %d hosts found; the scan is broken", len(found))
	}
	for h, where := range found {
		if _, ok := KnownHost(h); !ok {
			t.Errorf("%s (in %s) is in neither core.Hosts nor core.Sources: add it there and to SECURITY.md", h, where[0])
		}
	}
}

// SECURITY.md names every listed host, and the list has no stray entries.
func TestSecurityListsEveryHost(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "SECURITY.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	seen := map[string]bool{}
	for _, h := range Hosts {
		if seen[h.Host] {
			t.Errorf("%s is listed twice", h.Host)
		}
		seen[h.Host] = true
		if h.How != HostAsked && h.How != HostLoaded && h.How != HostOpened {
			t.Errorf("%s: unknown How %q", h.Host, h.How)
		}
		if h.Service == "" || h.When == "" {
			t.Errorf("%s: no service or no description", h.Host)
		}
		if !strings.Contains(doc, "`"+h.Host+"`") {
			t.Errorf("SECURITY.md does not name `%s`", h.Host)
		}
	}
	for _, s := range Sources {
		if !strings.Contains(doc, "`"+s.Host+"`") {
			t.Errorf("SECURITY.md does not name `%s` (%s)", s.Host, s.Label)
		}
	}
}

func TestKnownHost(t *testing.T) {
	for h, want := range map[string]string{
		"api.tvmaze.com": HostAsked, "en.wikipedia.org": HostAsked, "API.GitHub.com": HostAsked,
		"raw.githubusercontent.com": HostLoaded, "www.stremio.com": HostOpened, "kitsu.io": HostAsked,
	} {
		if got, ok := KnownHost(h); !ok || got != want {
			t.Errorf("KnownHost(%q) = %q, %v; want %q", h, got, ok, want)
		}
	}
	for _, h := range []string{"tvmaze.com.evil.test", "notgithub.com", "media-imdb.com.test"} {
		if _, ok := KnownHost(h); ok {
			t.Errorf("KnownHost(%q) = true", h)
		}
	}
}

// Hosts is the same set of addresses, services, ways and descriptions it was when the player sites were written out by
// hand (order is not part of it). A host dropped, added or reworded fails here; SECURITY.md follows from Hosts itself.
func TestHostsAsBefore(t *testing.T) {
	const playerSite = "The player's site, linked from its logo on your status while Link to the title's page is on."
	want := []HostInfo{
		{"api.github.com", "GitHub", HostAsked, "Check for updates is on: asks for the newest release."},
		{"github.com", "GitHub", HostAsked, "Check for updates is on: the release page when the API's hourly limit is used up, and the download."},
		{"release-assets.githubusercontent.com", "GitHub", HostAsked, "An update is installed: GitHub sends the download from here."},
		{"plex.tv", "Plex", HostAsked, "Signing in to Plex, while signed in (your servers), and signing out (ends the sign-in on Plex's side)."},
		{"clients.plex.tv", "Plex", HostAsked, "While signed in to Plex: your servers and their addresses."},
		{"link.stremio.com", "Stremio", HostAsked, "Signing in to Stremio (the link code)."},
		{"api.strem.io", "Stremio", HostAsked, "While signed in to Stremio: your library every 20 seconds, and signing out."},
		{"letterboxd.com", "Letterboxd", HostAsked, "Link to Letterboxd when it has the title is on: asks once per title (by its IMDb or TMDB id) whether Letterboxd has a page for it, then links that page from your status."},
		{"raw.githubusercontent.com", "GitHub", HostLoaded, "The player's logo on your status and in the preview."},
		{"image.tmdb.org", "TMDB", HostLoaded, "A cover found by TMDB (with your own TMDB key)."},
		{"app.plex.tv", "Plex", HostOpened, "The page where you approve the Plex sign-in."},
		{"stremio.com", "Stremio", HostOpened, "The page where you enter the Stremio link code."},
		{"www.imdb.com", "IMDb", HostOpened, "The title's page, linked from your status while Link to the title's page is on."},
		{"www.themoviedb.org", "TMDB", HostOpened, "The title's page, linked from your status; TMDB's credit on the Help tab."},
		{"www.tvmaze.com", "TVmaze", HostOpened, "The title's page, linked from your status; TVmaze's credit on the Help tab."},
		{"kitsu.io", "Kitsu", HostOpened, "The title's page, linked from your status (Kitsu is also a catalog)."},
		{"mpv.io", "mpv", HostOpened, playerSite},
		{"www.videolan.org", "VLC", HostOpened, playerSite},
		{"iina.io", "IINA", HostOpened, playerSite},
		{"kodi.tv", "Kodi", HostOpened, playerSite},
		{"www.smplayer.info", "SMPlayer", HostOpened, playerSite},
		{"jellyfin.org", "Jellyfin", HostOpened, playerSite},
		{"emby.media", "Emby", HostOpened, playerSite},
	}
	got := map[HostInfo]int{}
	for _, h := range Hosts {
		got[h]++
	}
	for _, w := range want {
		if got[w] != 1 {
			t.Errorf("Hosts has %d rows of %+v, want 1", got[w], w)
		}
		delete(got, w)
	}
	for h := range got {
		t.Errorf("Hosts has a row that was not there before: %+v", h)
	}
}
