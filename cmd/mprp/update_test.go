package main

import (
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/jsonx"
	"github.com/CptPakundo/MPRP/internal/store"
	"github.com/CptPakundo/MPRP/internal/updater"
)

// An automatic update only restarts the program when that interrupts nobody: nothing shown on Discord (a cleared
// pause counts as nothing) and no settings window open.
func TestQuietMoment(t *testing.T) {
	title := "Sample Show - S01E02"
	for _, c := range []struct {
		windows int32
		s       engine.Status
		want    bool
	}{
		{0, engine.Status{}, true},
		{0, engine.Status{NowPlaying: &title}, false},
		{0, engine.Status{NowPlaying: &title, Paused: true}, false},
		{0, engine.Status{NowPlaying: &title, Paused: true, PauseCleared: true}, true},
		{1, engine.Status{}, false},
	} {
		if got := quietMoment(c.windows, c.s); got != c.want {
			t.Errorf("windows %d, %+v: %v, want %v", c.windows, c.s, got, c.want)
		}
	}
}

// An update installs itself only with both switches on, a newer version the program can install, and not the version
// that was installed and did not start.
func TestAutoEnabled(t *testing.T) {
	on := store.App{CheckUpdates: true, AutoUpdate: true}
	newer := &updater.Info{Newer: true, CanInstall: true, Latest: "9.9.9"}
	for _, c := range []struct {
		name   string
		s      store.App
		i      *updater.Info
		failed string
		want   bool
	}{
		{"checks off", store.App{AutoUpdate: true}, newer, "", false},
		{"auto off", store.App{CheckUpdates: true}, newer, "", false},
		{"nothing newer", on, nil, "", false},
		{"cannot install", on, &updater.Info{Newer: true, Latest: "9.9.9"}, "", false},
		{"the failed version", on, newer, "9.9.9", false},
		{"an older failed version", on, newer, "9.9.8", true},
		{"all on", on, newer, "", true},
	} {
		if got := autoEnabled(c.s, c.i, c.failed); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// The marker an automatic update leaves is read once.
func TestAutoMarker(t *testing.T) {
	dir := t.TempDir()
	if from := takeAutoMarker(dir); from != "" {
		t.Fatalf("no marker: %q", from)
	}
	os.WriteFile(filepath.Join(dir, autoMarker), []byte("0.9.1\n"), 0o644)
	if from := takeAutoMarker(dir); from != "0.9.1" {
		t.Fatalf("marker: %q", from)
	}
	if from := takeAutoMarker(dir); from != "" {
		t.Fatalf("read twice: %q", from)
	}
}

func autoApp(t *testing.T) (*app, func() string) {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var logs []string
	lg := func(l slog.Level, m string) { mu.Lock(); logs = append(logs, l.String()+" "+m); mu.Unlock() }
	a := &app{st: st, log: lg, eng: engine.New(st.Config(), engine.Options{Log: lg})}
	return a, func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(logs, "\n") }
}

func setApp(t *testing.T, st *store.Store, js string) {
	t.Helper()
	p, _ := jsonx.Parse(`{"app":` + js + `}`)
	if err := st.Update(p.(*jsonx.Obj)); err != nil {
		t.Fatal(err)
	}
}

// Installing by itself needs both switches (on by default) and an update the program can install (not on macOS);
// it waits while a window is open, and gives up when switched off meanwhile.
func TestAutoInstallWaitsAndStops(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		a, _ := autoApp(t)
		s := systemUpdate
		s.autoWait = 10 * time.Millisecond
		a.upd.sys = &s
		if a.autoInstall() {
			t.Fatal("no update known: nothing to install")
		}
		a.upd.set(&updater.Info{Newer: true, Latest: "9.9.9"}) // a release the program can't install (macOS)
		if a.autoInstall() {
			t.Fatal("not installable")
		}
		a.upd.set(&updater.Info{Newer: true, CanInstall: true, Latest: "9.9.9"})
		setApp(t, a.st, `{"autoUpdate":false}`)
		if a.autoInstall() {
			t.Fatal("switched off")
		}
		setApp(t, a.st, `{"autoUpdate":true,"checkUpdates":false}`)
		if a.autoInstall() {
			t.Fatal("checks off")
		}
		setApp(t, a.st, `{"checkUpdates":true}`)
		a.windows.Store(1) // a settings window is open: not now
		if !a.autoInstall() || !a.upd.auto.Load() {
			t.Fatal("should wait for a quiet moment")
		}
		if !a.autoInstall() {
			t.Fatal("a second check while waiting says it is in hand")
		}
		time.Sleep(50 * time.Millisecond)
		if a.upd.installing.Load() {
			t.Fatal("installed while the window was open")
		}
		setApp(t, a.st, `{"autoUpdate":false}`)
		for i := 0; a.upd.auto.Load(); i++ {
			if i > 200 {
				t.Fatal("still waiting after it was switched off")
			}
			time.Sleep(10 * time.Millisecond)
		}
		if _, err := os.Stat(filepath.Join(a.st.Dir, autoMarker)); err == nil {
			t.Fatal("a marker was left without an install")
		}
	})
}

// At a quiet moment it installs; a failed install (here: the release has no file) leaves no marker behind and is
// left to the next check.
func TestAutoInstallAtQuietMoment(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		a, logs := autoApp(t)
		s := systemUpdate
		s.autoWait = 10 * time.Millisecond
		a.upd.sys = &s
		a.upd.set(&updater.Info{Newer: true, CanInstall: true, Latest: "9.9.9"})
		if !a.autoInstall() {
			t.Fatal("should install")
		}
		for i := 0; a.upd.auto.Load(); i++ {
			if i > 300 {
				t.Fatal("did not finish")
			}
			time.Sleep(10 * time.Millisecond)
		}
		l := logs()
		if !strings.Contains(l, "Installing 9.9.9 by itself") || !strings.Contains(l, "The automatic update to 9.9.9 failed") {
			t.Fatal(l)
		}
		if _, err := os.Stat(filepath.Join(a.st.Dir, autoMarker)); err == nil {
			t.Fatal("marker left after a failed install")
		}
	})
}

// An install that fails before the new copy is started (here: the release has no file to download) frees the install:
// a second one is tried and is not refused as running already.
func TestFailedInstallFreesTheInstall(t *testing.T) {
	a, _ := autoApp(t)
	a.upd.set(&updater.Info{Newer: true, CanInstall: true, Latest: "9.9.9"})
	for i := 1; i <= 2; i++ {
		err := a.installUpdate(nil)
		if err == nil {
			t.Fatalf("install %d: a release without its file cannot install", i)
		}
		if strings.Contains(err.Error(), "already being installed") {
			t.Fatalf("install %d was refused as running: the failed one did not free the install (%v)", i, err)
		}
		if a.upd.installing.Load() {
			t.Fatalf("after the failed install %d, installing is still set", i)
		}
	}
}

// installRig is an app with a newer version on a fake release server (which counts as GitHub) and an updateSys of its
// own: the new copy is a stand-in in the given mode (see TestCopyStandIn); a later start (the old version started
// again) is recorded, and the exit code is sent on exited.
type installRig struct {
	a        *app
	logs     func() string
	exited   chan int
	mu       sync.Mutex
	restarts []string // the arguments the old version was started again with (nil: it was not)
}

func newInstallRig(t *testing.T, newCopy string) *installRig {
	t.Helper()
	program := append([]byte(updater.Magic), make([]byte, fakeProgramSize)...)
	sum := sha256.Sum256(program)
	rel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".sha256") {
			fmt.Fprintf(w, "%x  program\n", sum)
			return
		}
		w.Write(program)
	}))
	t.Cleanup(rel.Close)
	old := updater.APIBase
	t.Cleanup(func() { updater.APIBase = old })
	updater.APIBase = rel.URL // the fake server counts as GitHub

	a, logs := autoApp(t)
	r := &installRig{a: a, logs: logs, exited: make(chan int, 1)}
	dir := t.TempDir()
	a.exe, a.ipcFile = filepath.Join(dir, "app.exe"), filepath.Join(dir, "ipc.json")
	os.WriteFile(a.exe, []byte("old"), 0o755)
	s := systemUpdate
	s.handOverDelay = 0
	s.exit = func(code int) { r.exited <- code }
	s.start = func(exe string, args ...string) (*os.Process, error) {
		if len(args) > 0 && args[0] == "--after-update" {
			return standIn(t, newCopy, a.ipcFile), nil
		}
		r.mu.Lock()
		r.restarts = append([]string{}, args...)
		r.mu.Unlock()
		return os.FindProcess(os.Getpid())
	}
	a.upd.sys = &s
	a.upd.set(&updater.Info{Newer: true, CanInstall: true, Latest: "9.9.9", URL: rel.URL + "/program", ShaURL: rel.URL + "/program.sha256"})
	return r
}

// waitExit waits for the hand-over to end and gives its exit code.
func (r *installRig) waitExit(t *testing.T) int {
	t.Helper()
	select {
	case code := <-r.exited:
		return code
	case <-time.After(handOverTestWait):
		t.Fatalf("the hand-over did not end\n%s", r.logs())
		return -1
	}
}

// An install whose new copy was started keeps the install taken: a second one is refused until this copy exits. A
// stand-in plays the new copy, which comes up, and the hand-over ends.
func TestStartedInstallKeepsTheInstall(t *testing.T) {
	r := newInstallRig(t, "up")
	a := r.a
	if err := a.installUpdate(nil); err != nil {
		t.Fatalf("install: %v\n%s", err, r.logs())
	}
	if !a.upd.installing.Load() {
		t.Fatal("the new copy was started: the install must stay taken")
	}
	if err := a.installUpdate(nil); err == nil || !strings.Contains(err.Error(), "already being installed") {
		t.Fatalf("a second install while the new copy takes over: %v", err)
	}
	if code := r.waitExit(t); code != 0 {
		t.Fatalf("the hand-over ended with %d\n%s", code, r.logs())
	}
}

// When the new copy ends at once, the old version is started again where the install came from: an automatic install
// (installUpdate given quiet) brings it back in the background, an install by hand with its window.
func TestInstallThatDidNotStartComesBackAsStarted(t *testing.T) {
	for _, c := range []struct {
		name  string
		quiet func() bool
		want  string
	}{
		{"by hand", nil, "--update-failed"},
		{"automatic", func() bool { return true }, "--update-failed --background"},
	} {
		r := newInstallRig(t, "exit")
		if err := r.a.installUpdate(c.quiet); err != nil {
			t.Fatalf("%s: install: %v\n%s", c.name, err, r.logs())
		}
		if code := r.waitExit(t); code != 0 {
			t.Fatalf("%s: the hand-over ended with %d\n%s", c.name, code, r.logs())
		}
		r.mu.Lock()
		got := strings.Join(r.restarts, " ")
		r.mu.Unlock()
		if got != c.want {
			t.Errorf("%s: the old version was started again with %q, want %q\n%s", c.name, got, c.want, r.logs())
		}
		if fileText(r.a.exe) != "old" {
			t.Errorf("%s: the old program file must be back: %q", c.name, fileText(r.a.exe))
		}
	}
}

const (
	// fakeProgramSize is the fake release's program file: over the updater's smallest believable program (1 MiB).
	fakeProgramSize = 1 << 20
	// handOverTestWait is how long a test waits for the stand-in and the hand-over to end.
	handOverTestWait = 20 * time.Second
)
