package store

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/jsonx"
)

type goldenStep struct {
	Patch  json.RawMessage `json:"patch"`
	Err    *string         `json:"err"`
	File   *string         `json:"file"`
	Values map[string]any  `json:"values"`
	App    App             `json:"app"`
}

// The recorded reference output carries a different default update source; that setting is checked on its own.
var reUpdateRepo = regexp.MustCompile(`"updateRepo": "[^"]*"`)

// openWindow and welcomeSeen are not part of the recorded output.
var reOpenWindow = regexp.MustCompile(`,\r?\n\s+"(openWindow|minimizeToTray|welcomeSeen|autoUpdate)": (true|false)`)

func TestStoreAgainstJS(t *testing.T) {
	f, err := os.Open("testdata/store.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, _ := gzip.NewReader(f)
	var g struct {
		Cases []struct {
			Start json.RawMessage `json:"start"`
			Steps []goldenStep    `json:"steps"`
		} `json:"cases"`
	}
	if err := json.NewDecoder(z).Decode(&g); err != nil {
		t.Fatal(err)
	}
	for ci, c := range g.Cases {
		dir := t.TempDir()
		if string(c.Start) != "null" {
			var v any
			json.Unmarshal(c.Start, &v)
			// the start file is written as JSON.stringify(start, null, 2) does, through jsonx, to keep key order
			pv, _ := jsonx.Parse(string(c.Start))
			os.WriteFile(filepath.Join(dir, "config.json"), []byte(jsonx.Stringify(pv, 2)), 0o644)
		}
		st, err := New(dir)
		if err != nil {
			t.Fatal(err)
		}
		for si, s := range c.Steps {
			patch, perr := jsonx.Parse(string(s.Patch))
			if perr != nil {
				t.Fatal(perr)
			}
			uerr := st.Update(patch.(*jsonx.Obj))
			switch {
			case s.Err == nil && uerr != nil:
				t.Errorf("case %d step %d %s: unexpected error %v", ci, si, s.Patch, uerr)
			case s.Err != nil && uerr == nil:
				t.Errorf("case %d step %d %s: want error %q", ci, si, s.Patch, *s.Err)
			case s.Err != nil && uerr.Error() != *s.Err:
				t.Errorf("case %d step %d: error %q want %q", ci, si, uerr.Error(), *s.Err)
			}
			b, _ := os.ReadFile(st.File)
			if s.File == nil {
				if len(b) != 0 {
					t.Errorf("case %d step %d: file written but JS wrote none", ci, si)
				}
			} else if want := reUpdateRepo.ReplaceAllString(*s.File, `"updateRepo": "-"`); reUpdateRepo.ReplaceAllString(reOpenWindow.ReplaceAllString(string(b), ""), `"updateRepo": "-"`) != want {
				t.Errorf("case %d step %d %s: file differs\n got  %s\n want %s", ci, si, s.Patch, b, want)
			}
			wantApp := s.App
			wantApp.OpenWindow = true // not part of the recorded output
			wantApp.AutoUpdate = true
			wantApp.MinimizeToTray = true
			wantApp.UpdateRepo = st.App().UpdateRepo // see reUpdateRepo
			if a := st.App(); !reflect.DeepEqual(a, wantApp) {
				t.Errorf("case %d step %d: app %+v want %+v", ci, si, a, wantApp)
			}
			got := st.Values()
			gb, _ := json.Marshal(got)
			var gv map[string]any
			json.Unmarshal(gb, &gv)
			if s.Values["clientId"] == core.FormerClientID {
				s.Values["clientId"] = core.DefaultClientID // recorded with the former default application; it reads as the current one
			}
			if !reflect.DeepEqual(gv, s.Values) {
				for k, v := range s.Values {
					if !reflect.DeepEqual(gv[k], v) {
						t.Errorf("case %d step %d: value %s = %#v want %#v", ci, si, k, gv[k], v)
					}
				}
			}
		}
	}
}

func TestReset(t *testing.T) {
	s := openStore(t, t.TempDir())
	patch, _ := jsonx.Parse(`{"settings":{"titleAsName":false},"app":{"autoStart":true,"startPresence":false}}`)
	if err := s.Update(patch.(*jsonx.Obj)); err != nil {
		t.Fatal(err)
	}
	if a := s.App(); !a.AutoStart || a.StartPresence {
		t.Fatalf("update not applied: %+v", a)
	}
	if err := s.Reset(); err != nil {
		t.Fatal(err)
	}
	if a := s.App(); a.AutoStart || !a.StartPresence || a.UpdateRepo != DefaultUpdateRepo {
		t.Fatalf("app not back to defaults: %+v", a)
	}
	if v := s.Values()["titleAsName"]; v != true {
		t.Fatalf("setting not back to default: %v", v)
	}
	if s.FirstRun() {
		t.Fatal("a reset must not bring the first-run welcome back")
	}
}

// A switch of the program's own settings starts at its default, is saved by an update and is back at the default after
// Restore defaults.
func TestAppSwitchDefaultSaveReset(t *testing.T) {
	for _, c := range []struct {
		name, key string
		def       bool
		get       func(App) bool
	}{
		{"openWindow", "openWindow", true, func(a App) bool { return a.OpenWindow }},
		{"welcomeSeen", "welcomeSeen", false, func(a App) bool { return a.WelcomeSeen }},
		{"autoUpdate", "autoUpdate", true, func(a App) bool { return a.AutoUpdate }},
		{"minimizeToTray", "minimizeToTray", true, func(a App) bool { return a.MinimizeToTray }},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := openStore(t, t.TempDir())
			if c.get(s.App()) != c.def {
				t.Fatalf("%s should start as %v", c.key, c.def)
			}
			patch, _ := jsonx.Parse(fmt.Sprintf(`{"app":{%q:%v}}`, c.key, !c.def))
			if err := s.Update(patch.(*jsonx.Obj)); err != nil {
				t.Fatal(err)
			}
			if c.get(s.App()) == c.def {
				t.Fatalf("%s=%v was not saved", c.key, !c.def)
			}
			if c.key == "welcomeSeen" {
				// the other program settings are untouched by it
				if a := s.App(); !a.StartPresence || !a.OpenWindow || !a.CheckUpdates || a.AutoStart {
					t.Errorf("other app settings changed: %+v", a)
				}
			}
			if err := s.Reset(); err != nil {
				t.Fatal(err)
			}
			if c.get(s.App()) != c.def {
				t.Fatalf("Restore defaults should bring %s back to %v", c.key, c.def)
			}
		})
	}
}

func TestUpdateRepoSetting(t *testing.T) {
	s := openStore(t, t.TempDir())
	if got := s.App().UpdateRepo; got != DefaultUpdateRepo {
		t.Fatalf("default update source = %q", got)
	}
	ok, _ := jsonx.Parse(`{"app":{"updateRepo":"someone/else"}}`)
	if err := s.Update(ok.(*jsonx.Obj)); err != nil || s.App().UpdateRepo != "someone/else" {
		t.Fatalf("valid source not saved: %v %q", err, s.App().UpdateRepo)
	}
	bad, _ := jsonx.Parse(`{"app":{"updateRepo":"not a repo"}}`)
	if err := s.Update(bad.(*jsonx.Obj)); err == nil {
		t.Fatal("an invalid source must be refused")
	}
	if got := s.App().UpdateRepo; got != "someone/else" {
		t.Fatalf("a refused value must not change the saved one: %q", got)
	}
}

func TestSourcesFieldClean(t *testing.T) {
	f, ok := ByKey("disabledSources")
	if !ok || f.Type != "sources" || len(f.Sources) == 0 {
		t.Fatalf("disabledSources should be a sources field with the service list: %+v", f)
	}
	// duplicates collapse and the catalog's order is kept
	got, err := Clean(f, []any{"wikipedia", "imdb", "wikipedia", "tmdb"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []any{"tmdb", "imdb", "wikipedia"}) {
		t.Errorf("got %#v", got)
	}
	// nothing switched off
	if got, err := Clean(f, nil); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Errorf("nil should mean an empty list, got %#v %v", got, err)
	}
	if got, err := Clean(f, []any{}); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Errorf("empty list: %#v %v", got, err)
	}
	// unknown ids and wrong shapes are refused
	if _, err := Clean(f, []any{"imdb", "no-such-service"}); err == nil {
		t.Error("an unknown service must be refused")
	}
	if _, err := Clean(f, "imdb"); err == nil {
		t.Error("a bare string is not a list")
	}
	if _, err := Clean(f, []any{42.0}); err == nil {
		t.Error("a number is not a service")
	}
}

func TestDisabledSourcesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Values()["disabledSources"]; !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("default should be an empty list, got %#v", got)
	}
	patch, _ := jsonx.Parse(`{"settings":{"disabledSources":["tvmaze","anilist"],"pauseClearMinutes":45}}`)
	if err := s.Update(patch.(*jsonx.Obj)); err != nil {
		t.Fatal(err)
	}
	cfg := s.Config()
	if cfg.SourceOn("tvmaze") || cfg.SourceOn("anilist") || !cfg.SourceOn("imdb") {
		t.Errorf("config does not reflect the switches: %v", cfg.DisabledSources)
	}
	if cfg.PauseClearMinutes != 45 {
		t.Errorf("pauseClearMinutes = %d", cfg.PauseClearMinutes)
	}
	// an emptied number box is refused, not saved as 0 ("never clear")
	blank, _ := jsonx.Parse(`{"settings":{"pauseClearMinutes":" "}}`)
	if err := s.Update(blank.(*jsonx.Obj)); err == nil || s.Config().PauseClearMinutes != 45 {
		t.Errorf("an empty box was accepted: %v, %d", err, s.Config().PauseClearMinutes)
	}
	// a fresh store reading the same folder sees the same thing, and the window gets the list back
	s2, _ := New(dir)
	if got := s2.Values()["disabledSources"]; !reflect.DeepEqual(got, []any{"tvmaze", "anilist"}) {
		t.Errorf("after reload: %#v", got)
	}
	if got := s2.Values()["pauseClearMinutes"]; got != float64(45) {
		t.Errorf("after reload pauseClearMinutes = %#v", got)
	}
	// Restore defaults brings everything back
	if err := s2.Reset(); err != nil {
		t.Fatal(err)
	}
	if c := s2.Config(); !c.SourceOn("tvmaze") || c.PauseClearMinutes != 30 {
		t.Errorf("reset should restore the defaults: %v %d", c.DisabledSources, c.PauseClearMinutes)
	}
}

func TestPauseClearMinutesValidation(t *testing.T) {
	f, ok := ByKey("pauseClearMinutes")
	if !ok {
		t.Fatal("pauseClearMinutes missing from the schema")
	}
	for in, want := range map[any]int{0.0: 0, 5.0: 5, "30": 30, 1440.0: 1440, 12.4: 12} {
		got, err := Clean(f, in)
		if err != nil || got != want {
			t.Errorf("Clean(%v) = %v, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []any{-1.0, 1441.0, "abc", "-5"} {
		if _, err := Clean(f, in); err == nil {
			t.Errorf("Clean(%v) should be refused", in)
		}
	}
}

func TestPrivacySectionLayout(t *testing.T) {
	var ids []string
	for _, s := range Sections {
		ids = append(ids, s.ID)
	}
	want := []string{"players", "look", "titles", "privacy", "advanced"}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("sections = %v, want %v", ids, want)
	}
	// showArtwork lives on the privacy tab only, once
	n := 0
	for _, s := range Sections {
		for _, f := range s.Fields {
			if f.Key == "showArtwork" {
				n++
				if s.ID != "privacy" {
					t.Errorf("showArtwork should be in the privacy section, found in %s", s.ID)
				}
			}
		}
	}
	if n != 1 {
		t.Errorf("showArtwork appears %d times", n)
	}
}

func TestLinesFieldClean(t *testing.T) {
	f, ok := ByKey("hideFiles")
	if !ok || f.Type != "lines" {
		t.Fatalf("hideFiles should be a lines field: %+v", f)
	}
	// text from the window: trimmed, blanks and duplicates dropped, order kept
	got, err := Clean(f, "  Private \r\n\r\n*.xyz\nPrivate\n   \nD:\\Videos\\Secret")
	if err != nil || !reflect.DeepEqual(got, []any{"Private", "*.xyz", `D:\Videos\Secret`}) {
		t.Errorf("from text: %#v %v", got, err)
	}
	// an array works too, and nothing means an empty list
	if got, err := Clean(f, []any{"a", " b ", "a"}); err != nil || !reflect.DeepEqual(got, []any{"a", "b"}) {
		t.Errorf("from array: %#v %v", got, err)
	}
	if got, err := Clean(f, nil); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Errorf("nil: %#v %v", got, err)
	}
	// limits and wrong shapes are refused
	long := strings.Repeat("x", maxLineLen+1)
	if _, err := Clean(f, long); err == nil {
		t.Error("an over-long entry must be refused")
	}
	var many []string
	for i := 0; i <= maxLines; i++ {
		many = append(many, fmt.Sprintf("entry %d", i))
	}
	if _, err := Clean(f, strings.Join(many, "\n")); err == nil {
		t.Error("too many entries must be refused")
	}
	if _, err := Clean(f, []any{"ok", 5.0}); err == nil {
		t.Error("a number is not an entry")
	}
	if _, err := Clean(f, true); err == nil {
		t.Error("a bool is not a list")
	}
}

func TestPrivacySettingsRoundTripAndHeadings(t *testing.T) {
	dir := t.TempDir()
	s, _ := New(dir)
	vals := s.Values()
	if _, has := vals[""]; has {
		t.Error("headings carry no value")
	}
	if vals["hideTitle"] != false || !reflect.DeepEqual(vals["hideFiles"], []any{}) {
		t.Errorf("defaults: hideTitle=%v hideFiles=%#v", vals["hideTitle"], vals["hideFiles"])
	}
	patch, _ := jsonx.Parse(`{"settings":{"hideTitle":true,"hideFiles":["Private","*.xyz"]}}`)
	if err := s.Update(patch.(*jsonx.Obj)); err != nil {
		t.Fatal(err)
	}
	c := openStore(t, dir).Config()
	if !c.HideTitle || !reflect.DeepEqual(c.HideFiles, []string{"Private", "*.xyz"}) {
		t.Errorf("after reload: %+v %v", c.HideTitle, c.HideFiles)
	}
	if err := s.Reset(); err != nil {
		t.Fatal(err)
	}
	if c := s.Config(); c.HideTitle || len(c.HideFiles) != 0 {
		t.Errorf("reset: %v %v", c.HideTitle, c.HideFiles)
	}
	// every heading is a pure label: no key, never a field a client can set
	for _, sec := range Sections {
		for _, f := range sec.Fields {
			if (f.Type == "heading") != (f.Key == "") {
				t.Errorf("field %+v: headings (and only headings) have no key", f)
			}
		}
	}
	// the window cannot save a heading
	bad, _ := jsonx.Parse(`{"settings":{"":"x"}}`)
	if err := s.Update(bad.(*jsonx.Obj)); err != nil {
		t.Errorf("an unknown key is ignored, got %v", err)
	}
}

// New2 reopens the store in the same folder (a fresh instance reading the saved file).
func openStore(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSectionsForEachSystem(t *testing.T) {
	keys := func(goos string) map[string]bool {
		m := map[string]bool{}
		for _, s := range SectionsFor(goos) {
			for _, f := range s.Fields {
				m[f.Key] = true
			}
		}
		return m
	}
	win, mac, linux := keys("windows"), keys("darwin"), keys("linux")
	if win["iinaPipe"] || win["mpris"] {
		t.Error("Windows shows no IINA or MPRIS setting")
	}
	if !mac["iinaPipe"] || mac["mpris"] {
		t.Error("macOS shows the IINA setting only")
	}
	if !linux["mpris"] || linux["iinaPipe"] {
		t.Error("Linux shows the MPRIS setting only")
	}
	// everything else is shown everywhere
	for _, f := range AllFields() {
		if len(f.OS) == 0 && !f.Legacy && f.Key != "" && !(win[f.Key] && mac[f.Key] && linux[f.Key]) {
			t.Errorf("%s should be shown everywhere", f.Key)
		}
	}
	// the legacy Fix a match lines are shown nowhere, but still validate
	for _, k := range []string{"artworkAliases", "artworkOverrides"} {
		if win[k] || mac[k] || linux[k] {
			t.Errorf("%s is shown", k)
		}
		if _, ok := ByKey(k); !ok {
			t.Errorf("%s must stay a known setting", k)
		}
	}
	// the hidden settings still validate (a config.json copied between systems keeps them)
	if _, ok := ByKey("iinaPipe"); !ok {
		t.Error("iinaPipe must stay a known setting")
	}
}

func TestPlexSignInIsSavedButNeverShownOrTyped(t *testing.T) {
	s := openStore(t, t.TempDir())
	keys := []string{"plexToken", "plexAccount", "plexUser", "plexServer", "notASetting"}
	if err := s.SetHidden(keys, map[string]any{"plexToken": "sample-token", "plexAccount": int64(12345), "plexUser": "SampleUser", "plexServer": "srv-1", "notASetting": "x"}); err != nil {
		t.Fatal(err)
	}
	c := openStore(t, s.Dir).Config()
	if c.PlexToken != "sample-token" || c.PlexAccount != 12345 || c.PlexUser != "SampleUser" || c.PlexServer != "srv-1" {
		t.Fatalf("saved %+v", c)
	}
	if b, _ := os.ReadFile(s.File); strings.Contains(string(b), "notASetting") {
		t.Error("only settings are written")
	}
	for k := range s.Values() {
		if strings.HasPrefix(k, "plex") && k != "plexAddress" {
			t.Errorf("the window must not receive %s", k)
		}
	}
	p, _ := jsonx.Parse(`{"settings":{"plexToken":"typed","plexAddress":"http://192.168.1.20:32400"}}`)
	if err := s.Update(p.(*jsonx.Obj)); err != nil {
		t.Fatal(err)
	}
	if c := s.Config(); c.PlexToken != "sample-token" || c.PlexAddress != "http://192.168.1.20:32400" {
		t.Errorf("the window can set the address, never the token: %+v", c)
	}
	if err := s.SetHidden([]string{"plexToken", "plexUser"}, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if c := s.Config(); c.PlexToken != "" || c.PlexUser != "" || c.PlexServer != "srv-1" {
		t.Errorf("signing out removes what it names: %+v", c)
	}
	_ = s.SetHidden([]string{"plexToken"}, map[string]any{"plexToken": "sample-token"})
	if err := s.Reset(); err != nil || s.Config().PlexToken != "" {
		t.Error("Restore defaults signs out of Plex")
	}
}

func TestSeenVersionIsOnlyWrittenOnceSet(t *testing.T) {
	s := openStore(t, t.TempDir())
	p, _ := jsonx.Parse(`{"app":{"checkUpdates":false}}`)
	if err := s.Update(p.(*jsonx.Obj)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(s.File); strings.Contains(string(b), "seenVersion") || s.App().SeenVersion != "" {
		t.Fatalf("written before a changelog was shown:\n%s", b)
	}
	p, _ = jsonx.Parse(`{"app":{"seenVersion":" 0.9.10 "}}`)
	if err := s.Update(p.(*jsonx.Obj)); err != nil {
		t.Fatal(err)
	}
	if a := openStore(t, s.Dir).App(); a.SeenVersion != "0.9.10" || a.CheckUpdates {
		t.Errorf("%+v", a)
	}
}

// SetSettings takes plain Go values, as the setup button hands them over (a port is an int).
func TestSetSettingsTakesPlainValues(t *testing.T) {
	st := openStore(t, t.TempDir())
	if err := st.SetSettings(map[string]any{"vlcPassword": "sample-pass", "vlcPort": 8081, "hideTitle": true}); err != nil {
		t.Fatal(err)
	}
	c := st.Config()
	if c.VlcPassword != "sample-pass" || c.VlcPort != 8081 || !c.HideTitle {
		t.Fatalf("saved: password %q, port %d, hideTitle %v", c.VlcPassword, c.VlcPort, c.HideTitle)
	}
	if err := st.SetSettings(map[string]any{"vlcPort": 0}); err == nil {
		t.Fatal("an invalid port must be refused")
	}
}

// Restore defaults is a sign-out everywhere that clears every setting, but this install's device ids stay, as they do
// after a sign-out: signing in again is then the same device, not a new one in the account's list.
func TestResetKeepsTheDeviceIDs(t *testing.T) {
	s := openStore(t, t.TempDir())
	err := s.SetHidden([]string{"plexToken", "plexUser", "plexClient", "jellyfinToken", "jellyfinDevice"}, map[string]any{
		"plexToken": "sample-token", "plexUser": "SampleUser", "plexClient": "plex-id-1", "jellyfinToken": "sample-jf", "jellyfinDevice": "jf-id-1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetSettings(map[string]any{"plexAddress": "http://192.168.1.20:32400"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Reset(); err != nil {
		t.Fatal(err)
	}
	c := s.Config()
	if c.PlexClient != "plex-id-1" || c.JellyfinDevice != "jf-id-1" {
		t.Errorf("the device ids are kept: %+v", c)
	}
	if c.PlexToken != "" || c.PlexUser != "" || c.PlexAddress != "" || c.JellyfinToken != "" {
		t.Errorf("everything else goes: %+v", c)
	}
	// a sign-out keeps the same two
	if err := s.SetHidden([]string{"plexToken"}, map[string]any{"plexToken": "sample-token"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHidden([]string{"plexToken"}, map[string]any{}); err != nil || s.Config().PlexClient != "plex-id-1" {
		t.Errorf("sign-out: %v %+v", err, s.Config())
	}
}

// While the start holds writes (after an update, until ipc.json shows that this copy runs), every change to
// config.json fails with ErrWritesHeld and the file's bytes stay as they were; once released, the same changes write.
func TestHeldWritesFail(t *testing.T) {
	const old = `{"artworkAliases": {"sample show": "Sample Series"}, "app": {"checkUpdates": false}}`
	dir := t.TempDir()
	s := openStore(t, dir)
	if err := os.WriteFile(s.File, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	patch := func() *jsonx.Obj {
		p, err := jsonx.Parse(`{"settings": {"hideTitle": true}}`)
		if err != nil {
			t.Fatal(err)
		}
		return p.(*jsonx.Obj)
	}
	writers := []struct {
		name  string
		write func() error
	}{
		{"Update", func() error { return s.Update(patch()) }},
		{"SetSettings", func() error { return s.SetSettings(map[string]any{"vlcPort": 8081}) }},
		{"SetHidden", func() error { return s.SetHidden([]string{"plexToken"}, map[string]any{"plexToken": "sample-token"}) }},
		{"MigrateMatchFixes", func() error { _, _, err := s.MigrateMatchFixes(); return err }},
		{"ChangeApp", func() error { return s.ChangeApp(func(a *App) { a.WelcomeSeen = true }) }},
		{"Reset", s.Reset},
	}

	s.HoldWrites()
	for _, w := range writers {
		if err := w.write(); !errors.Is(err, ErrWritesHeld) {
			t.Errorf("%s while writes are held: %v, want ErrWritesHeld", w.name, err)
		}
		if b, _ := os.ReadFile(s.File); string(b) != old {
			t.Fatalf("%s wrote config.json while writes are held:\n%s", w.name, b)
		}
		if _, err := os.Stat(s.File + ".tmp"); err == nil {
			t.Errorf("%s left config.json.tmp behind", w.name)
		}
	}

	s.ReleaseWrites()
	for _, w := range writers {
		before, _ := os.ReadFile(s.File)
		if err := w.write(); err != nil {
			t.Errorf("%s after ReleaseWrites: %v", w.name, err)
		}
		if after, _ := os.ReadFile(s.File); string(after) == string(before) {
			t.Errorf("%s after ReleaseWrites did not write config.json", w.name)
		}
	}
}

// An install that saved the former default Discord application uses the project's own; one of the user's own stays.
func TestFormerClientIDReadsAsTheDefault(t *testing.T) {
	for _, c := range []struct{ saved, want string }{
		{core.FormerClientID, core.DefaultClientID},
		{"123456789012345678", "123456789012345678"},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"clientId": "`+c.saved+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		s := openStore(t, dir)
		if got := s.Config().ClientID; got != c.want {
			t.Errorf("saved %s: engine uses %s, want %s", c.saved, got, c.want)
		}
		if got, _ := s.SettingsObj().M["clientId"].(string); got != c.want {
			t.Errorf("saved %s: the window shows %s, want %s", c.saved, got, c.want)
		}
	}
	if core.DefaultConfig().ClientID != core.DefaultClientID {
		t.Error("the default clientId is not DefaultClientID")
	}
}

// The release workflow refuses to publish from a repository whose name is not the one the code updates from: its first
// step reads DefaultUpdateRepo out of store.go with sed. That step must stay, and must find the constant as it is
// written here. The player logos are fetched from the same repository.
func TestReleaseChecksTheRepositoryName(t *testing.T) {
	wf, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	const sedExpr = `s/^const DefaultUpdateRepo = "\(.*\)"$/\1/p`
	if !strings.Contains(string(wf), sedExpr+`' internal/store/store.go`) || !strings.Contains(string(wf), `"$GITHUB_REPOSITORY" != "$want"`) {
		t.Fatal("release.yml no longer compares the repository's name with DefaultUpdateRepo")
	}
	src, err := os.ReadFile("store.go")
	if err != nil {
		t.Fatal(err)
	}
	// the sed expression as a Go regular expression, on the file as CI checks it out (LF)
	m := regexp.MustCompile(`(?m)^const DefaultUpdateRepo = "(.*)"$`).FindAllStringSubmatch(strings.ReplaceAll(string(src), "\r\n", "\n"), -1)
	if len(m) != 1 || m[0][1] != DefaultUpdateRepo {
		t.Fatalf("the workflow would read %v from store.go, want %q once", m, DefaultUpdateRepo)
	}
	if !strings.Contains(core.PlayerIconBase, "/"+DefaultUpdateRepo+"/") {
		t.Errorf("the player logos (%s) come from another repository than the updates (%s)", core.PlayerIconBase, DefaultUpdateRepo)
	}
}
