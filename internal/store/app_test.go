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
