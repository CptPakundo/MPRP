package store

import (
	"os"
	"strings"
	"testing"
)

// appBlock is config.json holding only the app block, as the store writes it: each line of keys a "name": value
// line, two spaces deeper than the block.
func appBlock(keys ...string) string {
	return "{\n  \"app\": {\n    " + strings.Join(keys, ",\n    ") + "\n  }\n}"
}

// The eight app keys with their defaults, in the order the file has always had (welcomeSeen last of them).
func defaultAppLines(checkUpdates string) []string {
	return []string{
		`"autoStart": false`,
		`"startPresence": true`,
		`"checkUpdates": ` + checkUpdates,
		`"autoUpdate": true`,
		`"updateRepo": "` + DefaultUpdateRepo + `"`,
		`"openWindow": true`,
		`"minimizeToTray": true`,
		`"welcomeSeen": false`,
	}
}

// The app block's bytes on disk: a program setting saved on an empty store writes all eight keys with their defaults
// in a fixed order; seenVersion is written only once set, after them; a key the program does not know moves after
// the eight on the next save; Restore defaults keeps only seenVersion.
func TestAppBlockOnDisk(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir)
	file := func() string {
		t.Helper()
		b, err := os.ReadFile(s.File)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	want := func(what, want string) {
		t.Helper()
		if got := file(); got != want {
			t.Errorf("%s: config.json is\n%s\nwant\n%s", what, got, want)
		}
	}

	if err := s.Update(patchOf(t, `{"app":{"checkUpdates":false}}`)); err != nil {
		t.Fatal(err)
	}
	want("one app setting saved", appBlock(defaultAppLines("false")...))

	if err := s.Update(patchOf(t, `{"app":{"seenVersion":" 0.9.10 "}}`)); err != nil {
		t.Fatal(err)
	}
	withVersion := append(defaultAppLines("false"), `"seenVersion": "0.9.10"`)
	want("seenVersion saved", appBlock(withVersion...))

	// another app setting keeps seenVersion last
	if err := s.Update(patchOf(t, `{"app":{"welcomeSeen":true}}`)); err != nil {
		t.Fatal(err)
	}
	withVersion[7] = `"welcomeSeen": true`
	want("welcomeSeen saved after seenVersion", appBlock(withVersion...))

	if err := s.Reset(); err != nil {
		t.Fatal(err)
	}
	want("after Restore defaults", appBlock(`"seenVersion": "0.9.10"`))

	// a key the program does not know, between two it knows, moves after the eight
	if err := os.WriteFile(s.File, []byte(`{"app":{"autoStart":true,"sampleOther":"x","welcomeSeen":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(patchOf(t, `{"app":{"openWindow":false}}`)); err != nil {
		t.Fatal(err)
	}
	want("an unknown key", appBlock(
		`"autoStart": true`,
		`"startPresence": true`,
		`"checkUpdates": true`,
		`"autoUpdate": true`,
		`"updateRepo": "`+DefaultUpdateRepo+`"`,
		`"openWindow": false`,
		`"minimizeToTray": true`,
		`"welcomeSeen": true`,
		`"sampleOther": "x"`,
	))
}

// An app switch from the window is on for true and "true" only: a number 1 is off (unlike Clean's rule for the
// presence settings, where 1 is on).
func TestAppBoolsFromTheWindow(t *testing.T) {
	s := openStore(t, t.TempDir())
	for _, c := range []struct {
		value string
		on    bool
	}{
		{`true`, true}, {`"true"`, true}, {`1`, false}, {`"1"`, false}, {`"yes"`, false}, {`"TRUE"`, false}, {`null`, false},
		{`false`, false}, {`0`, false},
	} {
		// start from on, so that each value has to turn it off
		if err := s.Update(patchOf(t, `{"app":{"autoStart":true}}`)); err != nil {
			t.Fatal(err)
		}
		if err := s.Update(patchOf(t, `{"app":{"autoStart":`+c.value+`}}`)); err != nil {
			t.Fatal(err)
		}
		if got := s.App().AutoStart; got != c.on {
			t.Errorf("autoStart %s: on = %v, want %v", c.value, got, c.on)
		}
		b, err := os.ReadFile(s.File)
		if err != nil {
			t.Fatal(err)
		}
		if line := `"autoStart": ` + map[bool]string{true: "true", false: "false"}[c.on]; !strings.Contains(string(b), line) {
			t.Errorf("autoStart %s: the file does not hold %s:\n%s", c.value, line, b)
		}
	}

	// Clean's rule for comparison: a number 1 is on there
	f, ok := ByKey("hideTitle")
	if !ok || f.Type != "bool" {
		t.Fatalf("hideTitle is %+v", f)
	}
	if v, err := Clean(f, float64(1)); v != true || err != nil {
		t.Errorf("Clean(1) = %v, %v; want true", v, err)
	}
}

// appChangeFiles are the config.json files the app changes are made on: none at all; an app block in no particular
// order, with a key the program does not know, seenVersion and numbers in the file around it; a saved former update
// source with a switch of the wrong kind; settings and no app block.
var appChangeFiles = []struct{ name, file string }{
	{"no file", ""},
	{"partial block", `{"port":13579,"small":0.1,"big":1e21,"app":{"seenVersion":"0.9.1","welcomeSeen":false,"sampleOther":[1,2.50],"autoStart":true},"tail":"z"}`},
	{"former source", `{"app":{"updateRepo":"CptPakundo/MPCvibedRPC","checkUpdates":"yes","autoStart":false}}`},
	{"no app block", `{"hideTitle":true,"tiny":-0.000001}`},
}

// appChangeBytes are the exact bytes of config.json after each change to the app block, on each of appChangeFiles
// (recorded from the program as it was before Store.ChangeApp; the key order and the numbers' form are kept).
var appChangeBytes = map[string]string{
	"no file / autoStart=false":          "{\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"no file / autoStart=true":           "{\n  \"app\": {\n    \"autoStart\": true,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"no file / welcomeSeen=true":         "{\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": true\n  }\n}",
	"no file / nothing":                  "{\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"no file / checkUpdates=false":       "{\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": false,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"no file / updateRepo":               "{\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"sample/repo\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"no file / seenVersion":              "{\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false,\n    \"seenVersion\": \"0.9.10\"\n  }\n}",
	"partial block / autoStart=false":    "{\n  \"port\": 13579,\n  \"small\": 0.1,\n  \"big\": 1e+21,\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false,\n    \"seenVersion\": \"0.9.1\",\n    \"sampleOther\": [\n      1,\n      2.5\n    ]\n  },\n  \"tail\": \"z\"\n}",
	"partial block / autoStart=true":     "{\n  \"port\": 13579,\n  \"small\": 0.1,\n  \"big\": 1e+21,\n  \"app\": {\n    \"autoStart\": true,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false,\n    \"seenVersion\": \"0.9.1\",\n    \"sampleOther\": [\n      1,\n      2.5\n    ]\n  },\n  \"tail\": \"z\"\n}",
	"partial block / welcomeSeen=true":   "{\n  \"port\": 13579,\n  \"small\": 0.1,\n  \"big\": 1e+21,\n  \"app\": {\n    \"autoStart\": true,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": true,\n    \"seenVersion\": \"0.9.1\",\n    \"sampleOther\": [\n      1,\n      2.5\n    ]\n  },\n  \"tail\": \"z\"\n}",
	"partial block / nothing":            "{\n  \"port\": 13579,\n  \"small\": 0.1,\n  \"big\": 1e+21,\n  \"app\": {\n    \"autoStart\": true,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false,\n    \"seenVersion\": \"0.9.1\",\n    \"sampleOther\": [\n      1,\n      2.5\n    ]\n  },\n  \"tail\": \"z\"\n}",
	"partial block / checkUpdates=false": "{\n  \"port\": 13579,\n  \"small\": 0.1,\n  \"big\": 1e+21,\n  \"app\": {\n    \"autoStart\": true,\n    \"startPresence\": true,\n    \"checkUpdates\": false,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false,\n    \"seenVersion\": \"0.9.1\",\n    \"sampleOther\": [\n      1,\n      2.5\n    ]\n  },\n  \"tail\": \"z\"\n}",
	"partial block / updateRepo":         "{\n  \"port\": 13579,\n  \"small\": 0.1,\n  \"big\": 1e+21,\n  \"app\": {\n    \"autoStart\": true,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"sample/repo\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false,\n    \"seenVersion\": \"0.9.1\",\n    \"sampleOther\": [\n      1,\n      2.5\n    ]\n  },\n  \"tail\": \"z\"\n}",
	"partial block / seenVersion":        "{\n  \"port\": 13579,\n  \"small\": 0.1,\n  \"big\": 1e+21,\n  \"app\": {\n    \"autoStart\": true,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false,\n    \"seenVersion\": \"0.9.10\",\n    \"sampleOther\": [\n      1,\n      2.5\n    ]\n  },\n  \"tail\": \"z\"\n}",
	"former source / autoStart=false":    "{\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": \"yes\",\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPCvibedRPC\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"former source / autoStart=true":     "{\n  \"app\": {\n    \"autoStart\": true,\n    \"startPresence\": true,\n    \"checkUpdates\": \"yes\",\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPCvibedRPC\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"former source / welcomeSeen=true":   "{\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": \"yes\",\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPCvibedRPC\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": true\n  }\n}",
	"former source / nothing":            "{\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": \"yes\",\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPCvibedRPC\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"former source / checkUpdates=false": "{\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": false,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPCvibedRPC\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"former source / updateRepo":         "{\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": \"yes\",\n    \"autoUpdate\": true,\n    \"updateRepo\": \"sample/repo\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"former source / seenVersion":        "{\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": \"yes\",\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPCvibedRPC\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false,\n    \"seenVersion\": \"0.9.10\"\n  }\n}",
	"no app block / autoStart=false":     "{\n  \"hideTitle\": true,\n  \"tiny\": -0.000001,\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"no app block / autoStart=true":      "{\n  \"hideTitle\": true,\n  \"tiny\": -0.000001,\n  \"app\": {\n    \"autoStart\": true,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"no app block / welcomeSeen=true":    "{\n  \"hideTitle\": true,\n  \"tiny\": -0.000001,\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": true\n  }\n}",
	"no app block / nothing":             "{\n  \"hideTitle\": true,\n  \"tiny\": -0.000001,\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"no app block / checkUpdates=false":  "{\n  \"hideTitle\": true,\n  \"tiny\": -0.000001,\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": false,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"no app block / updateRepo":          "{\n  \"hideTitle\": true,\n  \"tiny\": -0.000001,\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"sample/repo\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false\n  }\n}",
	"no app block / seenVersion":         "{\n  \"hideTitle\": true,\n  \"tiny\": -0.000001,\n  \"app\": {\n    \"autoStart\": false,\n    \"startPresence\": true,\n    \"checkUpdates\": true,\n    \"autoUpdate\": true,\n    \"updateRepo\": \"CptPakundo/MPRP\",\n    \"openWindow\": true,\n    \"minimizeToTray\": true,\n    \"welcomeSeen\": false,\n    \"seenVersion\": \"0.9.10\"\n  }\n}",
}

// Every change the program makes to the app block writes config.json byte for byte as it always has: the window's
// save (Update), and the program's own changes (Store.ChangeApp: an autoStart the system refused, set back; the
// welcome card marked as seen at start; a change of nothing, which still writes the block out).
func TestAppChangesWriteTheSameBytes(t *testing.T) {
	changes := []struct {
		name, patch string
		change      func(*App)
	}{
		{"autoStart=false", `{"app":{"autoStart":false}}`, func(a *App) { a.AutoStart = false }},
		{"autoStart=true", `{"app":{"autoStart":true}}`, func(a *App) { a.AutoStart = true }},
		{"welcomeSeen=true", `{"app":{"welcomeSeen":true}}`, func(a *App) { a.WelcomeSeen = true }},
		{"nothing", `{"app":{}}`, func(*App) {}},
		{"checkUpdates=false", `{"app":{"checkUpdates":false}}`, func(a *App) { a.CheckUpdates = false }},
		{"updateRepo", `{"app":{"updateRepo":" sample/repo "}}`, func(a *App) { a.UpdateRepo = " sample/repo " }},
		{"seenVersion", `{"app":{"seenVersion":"0.9.10"}}`, func(a *App) { a.SeenVersion = "0.9.10" }},
	}
	for _, f := range appChangeFiles {
		for _, c := range changes {
			for _, how := range []string{"Update", "ChangeApp"} {
				key := f.name + " / " + c.name
				dir := t.TempDir()
				if f.file != "" {
					if err := os.WriteFile(dir+"/config.json", []byte(f.file), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				s := openStore(t, dir)
				var err error
				if how == "Update" {
					err = s.Update(patchOf(t, c.patch))
				} else {
					err = s.ChangeApp(c.change)
				}
				if err != nil {
					t.Fatal(how, key, err)
				}
				b, err := os.ReadFile(s.File)
				if err != nil {
					t.Fatal(err)
				}
				if want, ok := appChangeBytes[key]; !ok || string(b) != want {
					t.Errorf("%s, %s: config.json is\n%s\nwant\n%s", how, key, b, want)
				}
			}
		}
	}
}
