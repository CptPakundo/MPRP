package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A log that passes its limit while the program runs is moved to .old and started again.
func TestLogRotatesWhileRunning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	l := newLogger(path)
	defer l.close()
	line := strings.Repeat("x", 1000)
	for i := 0; i < 1100; i++ {
		l.log(slog.LevelInfo, line)
	}
	old, err := os.Stat(path + ".old")
	if err != nil || old.Size() <= logLimit {
		t.Fatalf("no full .old file: %v", err)
	}
	cur, err := os.Stat(path)
	if err != nil || cur.Size() >= logLimit/2 {
		t.Fatalf("the log did not start again: %v", err)
	}
}

// The log file and the window's Log tab show each level as INFO, WARN or ERROR (the page colours a line by it).
func TestLogWritesLevelNames(t *testing.T) {
	l := newLogger(filepath.Join(t.TempDir(), "test.log"))
	defer l.close()
	l.log(slog.LevelInfo, "a")
	l.log(slog.LevelWarn, "b")
	l.log(slog.LevelError, "c")
	got := l.last(3)
	for i, want := range []string{" INFO a", " WARN b", " ERROR c"} {
		if !strings.Contains(got[i], "Z]"+want) {
			t.Errorf("line %d is %q, want it to contain Z]%s", i, got[i], want)
		}
	}
}
