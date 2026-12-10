package main

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"

	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/store"
)

// After an update nothing is written to config.json before ipc.json shows that this copy runs: every write encrypts
// the sign-ins, and the version before, put back if this copy does not come up, may not read them. A normal start
// makes the same writes before.
func TestStartWritesWaitForIPCAfterAnUpdate(t *testing.T) {
	const old = `{"artworkAliases": {"sample show": "Sample Series"}, "app": {"checkUpdates": false}}`
	for _, updating := range []bool{true, false} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		st, err := store.New(dir)
		if err != nil {
			t.Fatal(err)
		}
		a := &app{st: st, log: func(slog.Level, string) {}, ipcFile: st.IPCPath(), token: "t", plan: startPlan{mode: startMode{afterUpdate: updating}}}
		written := func() bool {
			b, _ := os.ReadFile(st.File)
			return string(b) != old
		}

		a.writeEarly(false)
		if written() == updating {
			t.Errorf("updating %v: config.json written before ipc.json: %v", updating, written())
		}
		a.announce(4321, false)
		if _, err := os.Stat(a.ipcFile); err != nil {
			t.Errorf("updating %v: no ipc.json", updating)
		}
		b, _ := os.ReadFile(st.File)
		if !strings.Contains(string(b), `"matchFixes"`) || !st.App().WelcomeSeen {
			t.Errorf("updating %v: the start's writes were not made:\n%s", updating, b)
		}
	}
}

// After an update run holds config.json's writes (Store.HoldWrites); announce releases them once ipc.json is written,
// and only then makes the start's writes, so they succeed and nothing is logged as unsaved.
func TestAnnounceReleasesHeldWrites(t *testing.T) {
	const old = `{"artworkAliases": {"sample show": "Sample Series"}, "app": {"checkUpdates": false}}`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	a := &app{st: st, log: func(l slog.Level, m string) { lines = append(lines, l.String()+" "+m) }, ipcFile: st.IPCPath(), token: "t",
		plan: startPlan{mode: startMode{afterUpdate: true}}}
	st.HoldWrites()

	a.writeEarly(false)
	if err := st.SetSettings(map[string]any{"hideTitle": true}); !errors.Is(err, store.ErrWritesHeld) {
		t.Fatalf("before announce a write must be held: %v", err)
	}
	if b, _ := os.ReadFile(st.File); string(b) != old {
		t.Fatalf("config.json written before ipc.json:\n%s", b)
	}
	a.announce(4321, false)
	if _, err := os.Stat(a.ipcFile); err != nil {
		t.Fatal("no ipc.json")
	}
	b, _ := os.ReadFile(st.File)
	if !strings.Contains(string(b), `"matchFixes"`) || !st.App().WelcomeSeen {
		t.Errorf("the start's writes were not made after announce:\n%s", b)
	}
	for _, l := range lines {
		if strings.Contains(l, "Could not") {
			t.Errorf("a start write failed: %s", l)
		}
	}
	if err := st.SetSettings(map[string]any{"hideTitle": true}); err != nil {
		t.Errorf("after announce writes are free again: %v", err)
	}
}
