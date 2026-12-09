package main

import (
	"strings"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/updater"
)

// An update found as the program starts does not install itself in the first moments: the players have not been
// asked yet and a window may be opening. It installs once that time is over (here it then fails: the release has
// no file).
func TestAutoInstallWaitsForTheStartToSettle(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		a, logs := autoApp(t)
		s := systemUpdate
		s.autoWait, s.settle = time.Hour, 300*time.Millisecond // the look after the start must not wait for autoWait
		a.upd.sys = &s
		a.busy()
		a.upd.set(&updater.Info{Newer: true, CanInstall: true, Latest: "9.9.9"})
		if !a.autoInstall() {
			t.Fatal("should wait and install")
		}
		time.Sleep(100 * time.Millisecond)
		if a.upd.installing.Load() || logs() != "" {
			t.Fatalf("installed while the start was settling: %s", logs())
		}
		for i := 0; a.upd.auto.Load(); i++ {
			if i > 300 {
				t.Fatal("did not install after the start had settled")
			}
			time.Sleep(10 * time.Millisecond)
		}
		if l := logs(); !strings.Contains(l, "Installing 9.9.9 by itself") {
			t.Fatal(l)
		}
	})
}

// A window that was just asked for counts as open before its page has loaded.
func TestOpeningAWindowIsNoQuietMoment(t *testing.T) {
	a, _ := autoApp(t)
	s := systemUpdate
	s.settle = time.Hour
	a.upd.sys = &s
	if a.settleLeft() > 0 {
		t.Fatal("nothing asked for a window yet")
	}
	a.busy() // what openWindow does first
	if left := a.settleLeft(); left < 59*time.Minute {
		t.Fatalf("settle left %v", left)
	}
}
