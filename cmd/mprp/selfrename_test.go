package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The program file is renamed only at a normal start, or after an update once its hand-over is over; never in the
// old version that came back after an update that did not start.
func TestWhenToRename(t *testing.T) {
	for _, c := range []struct {
		after, failed bool
		want          renameMoment
	}{
		{false, false, renameAtStart},
		{true, false, renameAfterHandOver},
		{false, true, renameNever},
		{true, true, renameNever},
	} {
		if got := whenToRename(c.after, c.failed); got != c.want {
			t.Errorf("after update %v, update failed %v: %v, want %v", c.after, c.failed, got, c.want)
		}
	}
}

// thisSystem skips where the program does not rename itself (macOS), and gives this system's former and current
// file names.
func thisSystem(t *testing.T) (former, current string) {
	t.Helper()
	former, current = formerFileName(runtime.GOOS, runtime.GOARCH)
	if former == "" {
		t.Skip("the program file is not renamed on " + runtime.GOOS)
	}
	return former, current
}

func TestRenameProgramFile(t *testing.T) {
	former, current := thisSystem(t)
	setup := func(t *testing.T, files map[string]string) (dir string) {
		dir = t.TempDir()
		for n, c := range files {
			os.WriteFile(filepath.Join(dir, n), []byte(c), 0o755)
		}
		return dir
	}
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }

	t.Run("renamed", func(t *testing.T) {
		dir := setup(t, map[string]string{former: "program"})
		now, level, msg := renameProgramFile(runtime.GOOS, runtime.GOARCH, filepath.Join(dir, former))
		if now != filepath.Join(dir, current) || level != slog.LevelInfo || !strings.Contains(msg, "renamed to "+current) {
			t.Fatalf("now %q, %s %q", now, level, msg)
		}
		if fileText(now) != "program" || exists(filepath.Join(dir, former)) {
			t.Error("the file was not renamed")
		}
	})
	t.Run("any other name is left alone", func(t *testing.T) {
		dir := setup(t, map[string]string{"dev-build": "program"})
		exe := filepath.Join(dir, "dev-build")
		if now, _, msg := renameProgramFile(runtime.GOOS, runtime.GOARCH, exe); now != exe || msg != "" || !exists(exe) {
			t.Errorf("now %q, msg %q", now, msg)
		}
	})
	t.Run("a second copy of the same file is moved aside", func(t *testing.T) {
		dir := setup(t, map[string]string{former: "program", current: "program"})
		now, level, msg := renameProgramFile(runtime.GOOS, runtime.GOARCH, filepath.Join(dir, former))
		if now != filepath.Join(dir, current) || level != slog.LevelInfo || !strings.Contains(msg, "second copy") {
			t.Fatalf("now %q, %s %q", now, level, msg)
		}
		if exists(filepath.Join(dir, former)) || fileText(now) != "program" {
			t.Error("the second copy is still there, or the other file changed")
		}
		// the file moved aside (still there where the system keeps a running program's file) goes at the next start
		removeFormerLeftovers(runtime.GOOS, runtime.GOARCH, now)
		if exists(filepath.Join(dir, former+".old")) {
			t.Error("the file moved aside is still there")
		}
	})
	t.Run("a different file of the new name: both stay", func(t *testing.T) {
		dir := setup(t, map[string]string{former: "program", current: "another program"})
		exe := filepath.Join(dir, former)
		now, level, msg := renameProgramFile(runtime.GOOS, runtime.GOARCH, exe)
		if now != exe || level != slog.LevelInfo || !strings.Contains(msg, "keeps its former name") {
			t.Fatalf("now %q, %s %q", now, level, msg)
		}
		if fileText(exe) != "program" || fileText(filepath.Join(dir, current)) != "another program" {
			t.Error("a file was changed")
		}
	})
	t.Run("a folder that cannot be written to", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("a read-only folder still allows renames on Windows")
		}
		dir := setup(t, map[string]string{former: "program"})
		os.Chmod(dir, 0o555)
		defer os.Chmod(dir, 0o755)
		exe := filepath.Join(dir, former)
		if f, err := os.Create(filepath.Join(dir, "probe")); err == nil { // running as root
			f.Close()
			t.Skip("the folder is writable all the same")
		}
		now, level, msg := renameProgramFile(runtime.GOOS, runtime.GOARCH, exe)
		if now != exe || level != slog.LevelWarn || !strings.Contains(msg, "keeps working") || !exists(exe) {
			t.Errorf("now %q, %s %q", now, level, msg)
		}
	})
}
