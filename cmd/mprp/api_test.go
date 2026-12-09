package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/CptPakundo/MPRP/internal/assets"
	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/updater"
)

// Every endpoint the settings page calls exists.
func TestEveryWindowCallHasAHandler(t *testing.T) {
	h := (&app{}).handlers()
	page := assets.UI + assets.JS
	names := []string{"start", "stop"} // chosen by the Show on Discord button
	for _, c := range regexp.MustCompile(`(?:api|act)\('([a-z-]+)'`).FindAllStringSubmatch(page, -1) {
		names = append(names, c[1])
	}
	for _, c := range regexp.MustCompile(`signInBox\('([a-z]+)'`).FindAllStringSubmatch(page, -1) {
		names = append(names, c[1], c[1]+"-signin", c[1]+"-cancel", c[1]+"-signout")
	}
	if len(names) < 30 {
		t.Fatalf("found only %d calls in the page", len(names))
	}
	for _, n := range names {
		if _, ok := h[n]; !ok {
			t.Errorf("the page calls /api/%s, which has no handler", n)
		}
	}
}

func TestTrayTooltip(t *testing.T) {
	title := "Sample Show S01E02"
	long := strings.Repeat("x", 80)
	for _, c := range []struct {
		s    engine.Status
		want string
	}{
		{engine.Status{}, "MPRP - Not showing on Discord"},
		{engine.Status{Running: true, NowPlaying: &title}, "MPRP - Sample Show S01E02"},
		{engine.Status{Running: true, Discord: "standby"}, "MPRP - No player found"},
		{engine.Status{Running: true, Discord: "connected"}, "MPRP - No player found"},
		{engine.Status{Running: true, Discord: "connected", PlayerAnswers: true}, "MPRP - Nothing playing"},
		{engine.Status{Running: true, Discord: "waiting"}, "MPRP - Waiting for Discord"},
		{engine.Status{Running: true, NowPlaying: &long}, ("MPRP - " + long)[:62]},
	} {
		if got := trayTooltip(c.s); got != c.want {
			t.Errorf("tooltip %q, want %q", got, c.want)
		}
	}
}

// The page's 256 px icon (/icon.png) is a PNG of that size.
func TestLogoPNG(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(logoPNG()))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 256 || b.Dy() != 256 {
		t.Errorf("icon.png is %dx%d, want 256x256", b.Dx(), b.Dy())
	}
}

// The changelog's newest entry is this version (a release cannot ship without one), the entries run newest first,
// and every line is short.
func TestChangelog(t *testing.T) {
	var log []struct {
		Version string   `json:"version"`
		Date    string   `json:"date"`
		Items   []string `json:"items"`
	}
	if err := json.Unmarshal([]byte(assets.Changelog), &log); err != nil {
		t.Fatal(err)
	}
	if len(log) == 0 || log[0].Version != version {
		t.Fatalf("the newest changelog entry must be %s (the version in main.go)", version)
	}
	date := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	for i, v := range log {
		if !date.MatchString(v.Date) || len(v.Items) == 0 {
			t.Errorf("%s: date %q, %d items", v.Version, v.Date, len(v.Items))
		}
		if i > 0 && (updater.Compare(v.Version, log[i-1].Version) >= 0 || v.Date > log[i-1].Date) {
			t.Errorf("%s comes after %s: newest first", v.Version, log[i-1].Version)
		}
		for _, it := range v.Items {
			if n := utf8.RuneCountInString(it); n < 10 || n > 130 {
				t.Errorf("%s: %d characters, keep it short: %q", v.Version, n, it)
			}
		}
	}
}
