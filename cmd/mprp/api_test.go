package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/png"
	"log/slog"
	"net/http"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/CptPakundo/MPRP/internal/assets"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/jsonx"
	"github.com/CptPakundo/MPRP/internal/store"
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
		{engine.Status{Running: true, Discord: "connected", PlayerAnswers: true, Hidden: true}, "MPRP - On your Never show list"},
		{engine.Status{Running: true, Discord: "standby", PlayerAnswers: true, Hidden: true}, "MPRP - On your Never show list"},
		{engine.Status{Hidden: true}, "MPRP - Not showing on Discord"},
		{engine.Status{Running: true, NowPlaying: &long}, ("MPRP - " + long)[:62]},
	} {
		if got := trayTooltip(c.s); got != c.want {
			t.Errorf("tooltip %q, want %q", got, c.want)
		}
	}
}

// A crash in a tray action is logged and ends only that action: the program goes on, and the next action works. The
// actions run on a goroutine of their own, as the tray runs them; unrecovered, the crash would end the test binary.
func TestTrayActionCrashIsLogged(t *testing.T) {
	a, logs := autoApp(t)
	opts := a.trayOptions()
	run := func(action func()) {
		done := make(chan struct{})
		go func() { defer close(done); action() }()
		<-done
	}
	eng := a.eng
	a.eng = nil // Start/Stop asks the engine: without one it crashes, as a bug would
	run(opts.OnToggle)
	const want = "ERROR The tray's Start/Stop stopped after an error: runtime error: invalid memory address or nil pointer dereference (at "
	if l := logs(); !strings.Contains(l, want) {
		t.Fatalf("the crash is not in the log:\n%s", l)
	}
	a.eng = eng
	run(opts.OnHide) // the store and the engine (not started) of a test app: nothing outside the test
	if !eng.Config().HideTitle || !a.st.Config().HideTitle {
		t.Errorf("Hide what I'm watching did not work after the crash:\n%s", logs())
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

// pageRequests are the endpoints whose handlers read their body into a request type, each with that type's decoding.
var pageRequests = map[string]func(*jsonx.Obj) any{
	"plex-server":       func(b *jsonx.Obj) any { return decodeBody[plexServerRequest](b) },
	"jellyfin-signin":   func(b *jsonx.Obj) any { return decodeBody[jellyfinSignInRequest](b) },
	"jellyfin-password": func(b *jsonx.Obj) any { return decodeBody[jellyfinPasswordRequest](b) },
	"player-setup":      func(b *jsonx.Obj) any { return decodeBody[playerSetupRequest](b) },
	"match-search":      func(b *jsonx.Obj) any { return decodeBody[matchSearchRequest](b) },
	"match-covers":      func(b *jsonx.Obj) any { return decodeBody[matchCoversRequest](b) },
}

// Every request type's json tags are the keys the page sends to its endpoint, no more and no fewer (a tag the page
// does not send would read as empty without a sound), and a body with every key filled fills every field.
func TestPageBodiesDecode(t *testing.T) {
	keyRe := regexp.MustCompile(`(?:^|,)\s*([A-Za-z_$][\w$]*)\s*:`)
	for name, decode := range pageRequests {
		calls := regexp.MustCompile(`(?:api|act)\('`+name+`', \{([^{}]*)\}`).FindAllStringSubmatch(assets.JS, -1)
		if len(calls) == 0 {
			t.Errorf("the page sends no body to %s", name)
			continue
		}
		typ := reflect.TypeOf(decode(jsonx.NewObj()))
		var tags []string
		for i := 0; i < typ.NumField(); i++ {
			tags = append(tags, typ.Field(i).Tag.Get("json"))
		}
		sort.Strings(tags)
		for _, c := range calls {
			var keys []string
			for _, k := range keyRe.FindAllStringSubmatch(c[1], -1) {
				keys = append(keys, k[1])
			}
			sort.Strings(keys)
			if strings.Join(keys, ",") != strings.Join(tags, ",") {
				t.Errorf("%s: the page sends the keys %v, %s reads %v", name, keys, typ.Name(), tags)
			}
		}
		full := jsonx.NewObj()
		for i := 0; i < typ.NumField(); i++ {
			var v any = "sample"
			switch typ.Field(i).Type.Kind() {
			case reflect.Bool:
				v = true
			case reflect.Float64, reflect.Interface:
				v = float64(7)
			}
			full.Set(typ.Field(i).Tag.Get("json"), v)
		}
		got := reflect.ValueOf(decode(full))
		for i := 0; i < typ.NumField(); i++ {
			if got.Field(i).IsZero() {
				t.Errorf("%s: %s.%s stays empty with %s", name, typ.Name(), typ.Field(i).Name, jsonx.Stringify(full, 0))
			}
		}
	}

	// text arrives as sent; a value of another type, or none, reads as empty, as it always has; n comes back as sent
	body := parseObj(t, `{"address":"http://a\"b\\c","user":" S\u00e4mple\u0001 ","password":"p\"w\\\u00e9\u2028\ud83d\ude00"}`)
	if r := decodeBody[jellyfinPasswordRequest](body); r.Address != `http://a"b\c` || r.User != " S\u00e4mple\x01 " || r.Password != "p\"w\\\u00e9\u2028\U0001F600" {
		t.Errorf("text: %+v", r)
	}
	if r := decodeBody[matchCoversRequest](parseObj(t, `{"name":7,"year":"2019","kind":null,"n":1.5}`)); r.Name != "" || r.Year != 0 || r.Kind != "" || r.N != 1.5 {
		t.Errorf("other types: %+v", r)
	}
	if r := decodeBody[matchCoversRequest](parseObj(t, `{"year":2019.9}`)); int(r.Year) != 2019 || r.N != nil {
		t.Errorf("a year with a fraction: %+v", r)
	}
	if r := decodeBody[playerSetupRequest](parseObj(t, `{"closePlayers":"true"}`)); r.ClosePlayers {
		t.Error(`closePlayers "true" (text) reads as on`)
	}
}

// The bodies the page sends reach what the handlers do: a Plex server chosen, a Jellyfin sign-in started, an Emby
// password sign-in, the covers of the other catalogs. (Set up the player connection is left out: it changes the real
// players' settings; TestPageBodiesDecode covers its body.)
func TestPageBodiesReachTheHandlers(t *testing.T) {
	tv := newFakePlexTV(t)
	p, st, _ := plexTestAccount(t, tv)
	if _, err := p.signIn(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "signed in to Plex", func() bool { s := p.state(); return s["signedIn"] == true && s["waiting"] == false })
	h := (&app{plex: p}).handlers()
	if _, err := h["plex-server"].Fn(parseObj(t, `{"id":"srv-b"}`)); err != nil || st.Config().PlexServer != "srv-b" {
		t.Errorf("plex-server: %v, server %q", err, st.Config().PlexServer)
	}

	jf := newFakeJellyfinServer(t, false)
	j, _, _ := jellyfinTestAccount(t)
	out, err := (&app{jellyfin: j}).handlers()["jellyfin-signin"].Fn(parseObj(t, `{"address":"`+jf.URL+`"}`))
	if s, _ := out.(map[string]any); err != nil || s["code"] != "654321" {
		t.Errorf("jellyfin-signin: %v %v", out, err)
	}
	j.StopWaiting()

	emby := newFakeJellyfinServer(t, true)
	e, est, _ := jellyfinTestAccount(t)
	out, err = (&app{jellyfin: e}).handlers()["jellyfin-password"].Fn(parseObj(t, `{"address":"`+emby.URL+`","user":" sample ","password":"secret"}`))
	if s, _ := out.(map[string]any); err != nil || s["signedIn"] != true || est.Config().JellyfinToken != "tok-pw" {
		t.Errorf("jellyfin-password: %v %v", out, err)
	}

	cfg := core.DefaultConfig()
	cfg.RequestGapMs = map[string]int{}
	stub := &catalogStub{}
	a := &app{eng: engine.New(cfg, engine.Options{HTTPClient: &http.Client{Transport: stub}, Log: func(slog.Level, string) {}})}
	out, _ = a.handlers()["match-covers"].Fn(parseObj(t, `{"name":"Sample Show","year":2019,"kind":"series","catalog":"IMDb","n":1}`))
	asked := stub.asked()
	if m := out.(map[string]any); m["n"] != float64(1) || len(asked) == 0 {
		t.Errorf("match-covers: %v, asked %v", m, asked)
	}
	for _, host := range asked {
		if strings.Contains(host, "imdb") {
			t.Errorf("match-covers asked %s, the catalog the window left out", host)
		}
	}
	// IMDb is asked when another catalog is left out
	stub2 := &catalogStub{}
	a2 := &app{eng: engine.New(cfg, engine.Options{HTTPClient: &http.Client{Transport: stub2}, Log: func(slog.Level, string) {}})}
	a2.handlers()["match-covers"].Fn(parseObj(t, `{"name":"Sample Show","year":2019,"kind":"series","catalog":"TVmaze","n":2}`))
	if !strings.Contains(strings.Join(stub2.asked(), " "), "imdb") {
		t.Errorf("match-covers without IMDb left out asked %v", stub2.asked())
	}
}

// A refused run-at-login change is logged with the cause the system gave, the saved value goes back to match the
// system, and the window's message stays as it was.
func TestRefusedAutoStartIsLoggedWithItsCause(t *testing.T) {
	a, logs := autoApp(t)
	if err := a.st.ChangeApp(func(s *store.App) { s.AutoStart = true }); err != nil {
		t.Fatal(err)
	}
	err := a.autoStartRefused(true, errors.New("exit status 1"))
	if err == nil || !strings.HasPrefix(err.Error(), "Could not change Start ") || !strings.HasSuffix(err.Error(), ": the system refused it.") {
		t.Errorf("the window's message changed: %v", err)
	}
	if got := logs(); !strings.Contains(got, ": exit status 1.") {
		t.Errorf("the log line does not name the cause:\n%s", got)
	}
	if a.st.App().AutoStart {
		t.Error("the saved value was not put back")
	}
}

// A failed update step that also failed to undo itself is one log line with both causes.
func TestOneLineJoinsBothCauses(t *testing.T) {
	err := errors.Join(errors.New("the new file could not be moved"), errors.New("the old file could not be put back"))
	if got := oneLine(err); strings.Contains(got, "\n") || !strings.Contains(got, "moved; the old file") {
		t.Errorf("%q", got)
	}
}
