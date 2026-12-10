package main

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The settings window's going quits the program only when the user closed the program's own window.
func TestCloseQuits(t *testing.T) {
	for _, c := range []struct {
		name                       string
		windows                    int32
		appWindow, inTray, leaving bool
		goos                       string
		want                       bool
	}{
		{"closed with its X", 0, true, false, false, "windows", true},
		{"Linux app window", 0, true, false, false, "linux", true},
		{"a window is open again (a reload)", 1, true, false, false, "windows", false},
		{"a tab of the user's browser", 0, false, false, false, "windows", false},
		{"minimised to the tray", 0, true, true, false, "windows", false},
		{"leaving already", 0, true, false, true, "windows", false},
		{"macOS closes to the menu bar", 0, true, false, false, "darwin", false},
	} {
		if got := closeQuits(c.windows, c.appWindow, c.inTray, c.leaving, c.goos); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// fakeWindow stands in for the settings window: whether it exists and is minimised, and whether a close is refused.
type fakeWindow struct {
	mu          sync.Mutex
	exists, min bool
	refuse      bool // a close is delivered but the window stays (a page dialog)
	undelivered bool // a close cannot even be delivered
	closes      int
}

func (w *fakeWindow) set(f func(w *fakeWindow)) { w.mu.Lock(); f(w); w.mu.Unlock() }

// The short waits of the tests.
const (
	testGoneWait    = 300 * time.Millisecond
	testGoneCheck   = 150 * time.Millisecond
	testCloseFailed = 60 * time.Millisecond
)

// fakeSys is the system's window functions with w in place of the window, short waits, and an X that counts its
// quits (a counted quit marks its app as quitting, so nothing real runs).
func fakeSys(w *fakeWindow) (sys *windowSys, quits func() int32) {
	n := &atomic.Int32{}
	sys = &windowSys{
		find: func(string) uintptr {
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.exists {
				return 7
			}
			return 0
		},
		state: func(h uintptr) (bool, bool) {
			w.mu.Lock()
			defer w.mu.Unlock()
			return h == 7 && w.exists, w.exists && w.min
		},
		close: func(uintptr) bool {
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.undelivered {
				return false
			}
			w.closes++
			if !w.refuse {
				w.exists = false
			}
			return true
		},
		quit:     func(a *app) { n.Add(1); a.quitting.Store(true) },
		goos:     "windows",
		goneWait: testGoneWait, goneCheck: testGoneCheck, goneEvery: 5 * time.Millisecond,
		minimiseEvery: 5 * time.Millisecond, notFoundEvery: 5 * time.Millisecond, closeFailedAfter: testCloseFailed,
	}
	return sys, n.Load
}
