package store

import (
	"errors"
	"os"
	"testing"

	"github.com/CptPakundo/MPRP/internal/jsonx"
)

func patchOf(t *testing.T, js string) *jsonx.Obj {
	t.Helper()
	v, err := jsonx.Parse(js)
	if err != nil {
		t.Fatal(err)
	}
	return v.(*jsonx.Obj)
}

// A config.json that cannot be read for a moment (a scanner holds it) is not an empty one: nothing is written over
// it, and readers keep the last good values.
func TestUnreadableConfigIsNeverOverwritten(t *testing.T) {
	s := openStore(t, t.TempDir())
	s.retryWait = 0
	if err := s.Update(patchOf(t, `{"settings":{"hideTitle":true,"vlcPassword":"pw"},"app":{"checkUpdates":false}}`)); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(s.File)
	if err != nil {
		t.Fatal(err)
	}
	tries := 0
	s.readFile = func(string) ([]byte, error) { tries++; return nil, errors.New("sharing violation") }

	if err := s.Update(patchOf(t, `{"settings":{"hideTitle":false}}`)); err == nil {
		t.Fatal("Update on an unreadable file must fail")
	}
	if tries != 5 {
		t.Errorf("tried %d times, want 5", tries)
	}
	if err := s.SetHidden([]string{"plexToken"}, map[string]any{"plexToken": "x"}); err == nil {
		t.Fatal("SetHidden on an unreadable file must fail")
	}
	if err := s.ChangeApp(func(a *App) { a.WelcomeSeen = true }); err == nil {
		t.Fatal("ChangeApp on an unreadable file must fail")
	}
	if err := s.Reset(); err == nil {
		t.Fatal("Reset on an unreadable file must fail")
	}
	if cfg := s.Config(); !cfg.HideTitle || cfg.VlcPassword != "pw" {
		t.Errorf("Config() lost the last good values: %+v", cfg)
	}
	if s.App().CheckUpdates {
		t.Error("App() lost the last good values")
	}

	s.readFile = nil
	after, _ := os.ReadFile(s.File)
	if string(after) != string(before) {
		t.Errorf("config.json changed:\n%s\nwas:\n%s", after, before)
	}
	if err := s.Update(patchOf(t, `{"settings":{"hideTitle":false}}`)); err != nil {
		t.Fatal(err)
	}
	if cfg := s.Config(); cfg.HideTitle || cfg.VlcPassword != "pw" {
		t.Errorf("after the file is readable again: %+v", cfg)
	}
}

// A config.json that is not JSON (a hand edit that went wrong) counts as empty, and what was in it is kept beside it.
func TestBrokenConfigIsKept(t *testing.T) {
	s := openStore(t, t.TempDir())
	const broken = `{"settings": {"hideTitle": true,`
	if err := os.WriteFile(s.File, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(patchOf(t, `{"settings":{"hideTitle":false}}`)); err != nil {
		t.Fatal(err)
	}
	if kept, _ := os.ReadFile(s.File + ".broken"); string(kept) != broken {
		t.Errorf("config.json.broken holds %q", kept)
	}
}

// A file that does not exist is still the first run: an empty configuration that can be saved.
func TestMissingConfigStillWorks(t *testing.T) {
	s := openStore(t, t.TempDir())
	if !s.FirstRun() {
		t.Fatal("expected first run")
	}
	if s.Config().HideTitle {
		t.Error("defaults expected")
	}
	if err := s.Update(patchOf(t, `{"settings":{"hideTitle":true}}`)); err != nil {
		t.Fatal(err)
	}
	if !s.Config().HideTitle {
		t.Error("not saved")
	}
}
