//go:build !windows

package autostart

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The login item through the public entry points, with the home folders in temp folders (macOS's os.UserHomeDir reads
// $HOME). The file name keeps it off Windows, where these calls write the registry.
func TestLoginItemEntryPoints(t *testing.T) {
	home, cfg, data := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("MPRP_HOME", data)
	const exe, newExe = "/opt/sample/MPRP", "/opt/other/MPRP"
	item := loginItemPath(runtime.GOOS, home, cfg)
	if item == "" || !filepath.IsAbs(item) {
		t.Fatalf("the login item's path: %q", item)
	}

	if Get(exe) {
		t.Error("a login item before any was written")
	}
	if Set(true, exe) != nil || !Get(exe) {
		t.Fatal("Set(true) did not write a login item that Get finds")
	}
	if b, err := os.ReadFile(item); err != nil || string(b) != loginItem(runtime.GOOS, exe, data) {
		t.Errorf("the login item %s: %q, %v", item, b, err)
	}
	if !Refresh(exe) || !Get(exe) {
		t.Error("Refresh")
	}

	note := FollowRename(exe, newExe)
	if want := "The login item " + item + " now starts " + newExe + "."; note != want {
		t.Errorf("FollowRename: %q, want %q", note, want)
	}
	if b, _ := os.ReadFile(item); string(b) != loginItem(runtime.GOOS, newExe, data) {
		t.Errorf("the login item after the rename: %q", b)
	}
	if Get(exe) || !Get(newExe) {
		t.Error("the login item should start the new program now")
	}

	if Set(false, newExe) != nil || Get(newExe) {
		t.Error("Set(false) left the login item")
	}
	if _, err := os.Stat(item); !os.IsNotExist(err) {
		t.Errorf("the login item is still there: %v", err)
	}
	if Set(false, newExe) != nil {
		t.Error("removing a login item that is not there is not a failure")
	}
}
