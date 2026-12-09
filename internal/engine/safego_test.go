package engine

import (
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// A panic in a background goroutine is logged and ends only that goroutine.
func TestGoLogsAPanicInsteadOfCrashing(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var lines []string
	done := make(chan struct{})
	log := func(level slog.Level, msg string) {
		mu.Lock()
		lines = append(lines, level.String()+" "+msg)
		mu.Unlock()
		close(done)
	}
	Go(log, "the sample watch", func() { panic("boom") })
	<-done
	mu.Lock()
	defer mu.Unlock()
	if len(lines) != 1 || !strings.Contains(lines[0], "ERROR the sample watch stopped after an error: boom") {
		t.Fatalf("got %q", lines)
	}
	ran := make(chan struct{})
	Go(nil, "quiet", func() { close(ran) }) // a nil log is fine
	<-ran
}

// samplePanic dereferences a nil pointer, as a bug would.
func samplePanic(p *Status) bool { return p.Running }

// Safe logs a panic at ERROR, with the functions it happened in (no file paths), and returns: the caller goes on.
func TestSafeLogsAPanicAndReturns(t *testing.T) {
	t.Parallel()
	var lines []string
	log := func(level slog.Level, msg string) { lines = append(lines, level.String()+" "+msg) }
	Safe(log, "The sample action", func() { samplePanic(nil) })
	if len(lines) != 1 {
		t.Fatalf("got %q", lines)
	}
	t.Logf("logged: %s", lines[0])
	const want = "ERROR The sample action stopped after an error: runtime error: invalid memory address or nil pointer dereference (at engine.samplePanic:"
	if !strings.HasPrefix(lines[0], want) || !strings.Contains(lines[0], " < engine.TestSafeLogsAPanicAndReturns.func") {
		t.Errorf("got  %q\nwant %q...", lines[0], want)
	}
	if strings.ContainsAny(lines[0], `\`) || strings.Contains(lines[0], ".go") || strings.Contains(lines[0], "engine.Safe") {
		t.Errorf("the line names a file or Safe itself: %q", lines[0])
	}
	ran := false
	Safe(nil, "quiet", func() { panic("boom") }) // a nil log is fine
	Safe(log, "The next action", func() { ran = true })
	if !ran || len(lines) != 1 {
		t.Errorf("the next action did not run as usual (ran %v, log %q)", ran, lines)
	}
}
