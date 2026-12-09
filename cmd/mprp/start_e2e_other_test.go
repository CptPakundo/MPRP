//go:build !windows

package main

import (
	"bytes"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/updater"
)

// startCfg is the config.json of every start case: no window, nothing shown, no update check, nothing started at login.
// The built program never asks GitHub (MPRP_UPDATE_API points at a closed local port, and checkUpdates is off as well).
const startCfg = `"app":{"openWindow":false,"startPresence":false,"checkUpdates":false,"welcomeSeen":true,"autoStart":false}`

// deadAPI is an address nothing listens on.
const deadAPI = "http://127.0.0.1:1"

// startCase starts the built program with the given arguments in a throwaway data folder holding extra (config.json
// members before "app", each ending in a comma) and the given marker files. It waits until the program announced itself
// (ipc.json) and gives the folder, a reader of the log and the program's API. The program is quit when the test ends.
func startCase(t *testing.T, exe, root string, extra string, files map[string]string, args ...string) (home string, logText func() string, a api) {
	t.Helper()
	home = filepath.Join(root, "home")
	user := filepath.Join(root, "user") // a home folder of its own: nothing here may reach the real one
	for _, d := range []string{home, user, filepath.Join(root, "run")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte("{"+extra+startCfg+"}"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(home, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env := append(os.Environ(), "MPRP_HOME="+home, "HOME="+user, "XDG_CONFIG_HOME="+filepath.Join(user, "config"), "XDG_DATA_HOME="+filepath.Join(user, "data"),
		"XDG_RUNTIME_DIR="+filepath.Join(root, "run"), "MPRP_UPDATE_API="+deadAPI, "DISPLAY=", "DBUS_SESSION_BUS_ADDRESS=", "PATH=/nonexistent", "MPRP_BROWSER=none", "MPRP_FOREGROUND=1")
	cmd := exec.Command(exe, args...)
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go cmd.Wait()
	t.Cleanup(func() {
		cmd.Process.Kill()
		if x, ok := readIPC(home); ok {
			x.call(t, "POST", "quit", "{}")
		}
	})
	waitFor(t, "ipc.json", func() bool { var ok bool; a, ok = readIPC(home); return ok })
	return home, func() string { b, _ := os.ReadFile(filepath.Join(home, "mprp.log")); return string(b) }, a
}

// quitCase quits the program through its API and waits until it is gone.
func quitCase(t *testing.T, home string, a api) {
	t.Helper()
	a.call(t, "POST", "quit", "{}")
	waitFor(t, "ipc.json removed", func() bool { _, ok := readIPC(home); return !ok })
	waitGone(t, a.pid)
}

// hasLogLine reports whether the log has a line that is exactly this level and message (after its time stamp).
func hasLogLine(log string, level slog.Level, msg string) bool {
	for _, l := range strings.Split(log, "\n") {
		if i := strings.Index(l, "] "); strings.HasPrefix(l, "[") && i > 0 && l[i+2:] == level.String()+" "+msg {
			return true
		}
	}
	return false
}

func fileExists(path string) bool { _, err := os.Stat(path); return err == nil }

// The real program's start decisions, as the maintainer sees them in the log and the data folder: what a start after an
// update, a stale marker, a failed update and a start in the background say and leave. One build, one throwaway data
// folder per case. Not on Windows (by its file name): a start there would reach the computer's run-at-login value; the
// Windows smoke test in CI covers the start there.
func TestEndToEndStartModes(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "app")
	build(t, "3.0.0", exe)
	short := func(t *testing.T) string {
		if runtime.GOOS != "darwin" { // a socket path may only be 104 bytes long there; no socket is made here, but keep the folder short
			return t.TempDir()
		}
		d, err := os.MkdirTemp("/tmp", "e2e")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(d) })
		return d
	}
	cfgHas := func(t *testing.T, home string) {
		t.Helper()
		if b, _ := os.ReadFile(filepath.Join(home, "config.json")); !strings.Contains(string(b), `"checkUpdates":false`) && !strings.Contains(string(b), `"checkUpdates": false`) {
			t.Errorf("the case's config lost checkUpdates false:\n%s", b)
		}
	}

	t.Run("after an update", func(t *testing.T) {
		const old = `"artworkAliases":{"sample movie":"Sample Film"},`
		home, logText, a := startCase(t, exe, short(t), old, map[string]string{updater.AutoMarker: "0.9.0\n"}, "--after-update")
		if fileExists(filepath.Join(home, updater.AutoMarker)) {
			t.Error("the marker of the automatic update must be gone once it is read")
		}
		// the writes the start holds back until ipc.json shows this copy runs: they come right after it
		waitFor(t, "the old lines written as fixes", func() bool {
			b, _ := os.ReadFile(filepath.Join(home, "config.json"))
			return strings.Contains(string(b), "matchFixes")
		})
		l := logText()
		if !hasLogLine(l, slog.LevelInfo, "MPRP 3.0.0 starting after updating itself from 0.9.0 in the background.") {
			t.Errorf("start line missing:\n%s", l)
		}
		for _, bad := range []string{"Could not save", "Could not mark"} {
			if strings.Contains(l, bad) {
				t.Errorf("the log has %q:\n%s", bad, l)
			}
		}
		cfgHas(t, home)
		quitCase(t, home, a)
	})

	t.Run("a stale marker without --after-update", func(t *testing.T) {
		home, logText, a := startCase(t, exe, short(t), "", map[string]string{updater.AutoMarker: "0.9.0\n"})
		if fileExists(filepath.Join(home, updater.AutoMarker)) {
			t.Error("a stale marker must go, so a later update by hand is not taken for an automatic one")
		}
		if l := logText(); !hasLogLine(l, slog.LevelInfo, "MPRP 3.0.0 starting.") || strings.Contains(l, "updating itself") {
			t.Errorf("the start line must be exactly the plain one:\n%s", l)
		}
		cfgHas(t, home)
		quitCase(t, home, a)
	})

	t.Run("after an update that did not start", func(t *testing.T) {
		home, logText, a := startCase(t, exe, short(t), "", map[string]string{updater.FailedMarker: "9.9.9\n"}, "--update-failed")
		want := "The update to 9.9.9 did not start, so 3.0.0 is back. That version is not installed by itself again; a newer one will be."
		if l := logText(); !hasLogLine(l, slog.LevelWarn, want) {
			t.Errorf("the log lacks the whole line %q:\n%s", want, l)
		}
		cfgHas(t, home)
		quitCase(t, home, a)
	})

	t.Run("in the background", func(t *testing.T) {
		home, logText, a := startCase(t, exe, short(t), "", nil, "--background")
		if l := logText(); !hasLogLine(l, slog.LevelInfo, "MPRP 3.0.0 starting in the background.") {
			t.Errorf("start line missing:\n%s", l)
		}
		cfgHas(t, home)
		quitCase(t, home, a)
	})
}
