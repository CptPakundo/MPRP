package main

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/server"
)

const (
	// hungProofWait is how long the hand-over waits for a new copy that hangs: longer than every wait of fakeSys, so a
	// window taken for closed would have quit the program by then.
	hungProofWait = 2 * (testGoneWait + testGoneCheck)
	// quitHeldFor is how long a quit is watched for not going on while a swap runs.
	quitHeldFor = 100 * time.Millisecond
	// swapLine is logged as the swap begins.
	swapLine = "Update downloaded; restarting."
)

// withServer gives the rig's app what a real quit ends: a server that counts its windows, and the accounts.
func (r *installRig) withServer(t *testing.T) {
	t.Helper()
	a := r.a
	a.token, a.quitDone = "tok", make(chan struct{})
	a.plex = &plexAccount{st: a.st, eng: a.eng, log: a.log}
	a.stremio = &stremioAccount{st: a.st, eng: a.eng, log: a.log}
	a.jellyfin = &jellyfinAccount{st: a.st, eng: a.eng, log: a.log}
	a.srv = server.New(server.Options{Token: a.token, OnWindow: func(open bool) {
		if open {
			a.windowOpened()
		} else {
			a.windowClosed()
		}
	}})
	if _, err := a.srv.Listen(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.srv.Close)
}

// openPage connects as the settings window's page does, and takes the window away when that connection ends, as the
// browser does when the hand-over closes it.
func (r *installRig) openPage(t *testing.T, w *fakeWindow) {
	t.Helper()
	req, _ := http.NewRequest("GET", "http://127.0.0.1:"+strconv.Itoa(r.a.srv.Port())+"/api/alive", nil)
	req.Header.Set("X-Token", r.a.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("the page did not connect: %v %v", res, err)
	}
	go func() {
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
		w.set(func(w *fakeWindow) { w.exists = false })
	}()
	for end := time.Now().Add(handOverTestWait); r.a.windows.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the page was not counted as a window")
		}
	}
}

// An update installed from the settings window: the hand-over closes the window itself, which is not its X. The old
// copy stays, and puts the old version back when the new one hangs. With and without a known window handle (Windows
// and Linux tell a closed window apart in different ways).
func TestInstallFromTheWindowKeepsTheWayBack(t *testing.T) {
	for _, c := range []struct {
		name   string
		handle uintptr
	}{{"window handle known", 7}, {"window handle not known", 0}} {
		t.Run(c.name, func(t *testing.T) {
			r := newInstallRig(t, "hang")
			a := r.a
			a.upd.sys.proofWait = hungProofWait
			w := &fakeWindow{exists: true}
			sys, quits := fakeSys(w)
			a.winSys = sys
			r.withServer(t)
			r.openPage(t, w)
			a.appWindow.Store(true)
			a.winHandle.Store(c.handle)

			if err := a.installUpdate(nil); err != nil {
				t.Fatalf("install: %v\n%s", err, r.logs())
			}
			code := r.waitExit(t)
			if quits() != 0 {
				t.Errorf("the window the hand-over closed was taken for its X: the old copy quit\n%s", r.logs())
			}
			r.mu.Lock()
			restarted := strings.Join(r.restarts, " ")
			r.mu.Unlock()
			if code != 0 || restarted != "--update-failed" || fileText(a.exe) != "old" {
				t.Errorf("exit code %d, restarted with %q, program file %q\n%s", code, restarted, fileText(a.exe), r.logs())
			}
		})
	}
}

// A quit waits for a swap that runs: the program never ends between its two renames.
func TestQuitWaitsForTheSwap(t *testing.T) {
	r := newInstallRig(t, "up")
	r.withServer(t)
	r.a.upd.swapping.Lock()
	r.a.quit()
	select {
	case <-r.a.quitDone:
		t.Error("the program quit in the middle of a swap")
	case <-time.After(quitHeldFor):
	}
	r.a.upd.swapping.Unlock()
	r.waitQuit(t)
}

func (r *installRig) waitQuit(t *testing.T) {
	t.Helper()
	select {
	case <-r.a.quitDone:
	case <-time.After(handOverTestWait):
		t.Fatalf("the quit did not end\n%s", r.logs())
	}
}

// A quit during an install wins, before the swap and in the middle of it: no new copy is started, and the program file
// is this version's.
func TestQuitDuringAnInstallWins(t *testing.T) {
	for _, c := range []struct {
		name   string
		quitAt string // the log line at which the user quits ("": before the swap begins)
	}{{"before the swap", ""}, {"during the swap", swapLine}} {
		t.Run(c.name, func(t *testing.T) {
			r := newInstallRig(t, "up")
			a := r.a
			r.withServer(t)
			log := a.log
			a.log = func(l slog.Level, m string) {
				log(l, m)
				if m == c.quitAt {
					a.quit()
				}
			}
			a.upd.sys.start = func(string, ...string) (*os.Process, error) {
				t.Error("a copy was started although the user quit")
				return nil, errors.New("no copy here")
			}
			if c.quitAt == "" {
				a.quit()
			}
			if err := a.installUpdate(nil); !errors.Is(err, errQuitting) {
				t.Errorf("install: %v, want %v", err, errQuitting)
			}
			r.waitQuit(t)
			if swapped := strings.Contains(r.logs(), swapLine); swapped != (c.quitAt != "") {
				t.Errorf("a swap began: %v\n%s", swapped, r.logs())
			}
			if fileText(a.exe) != "old" {
				t.Errorf("program file %q, want this version's\n%s", fileText(a.exe), r.logs())
			}
			if _, err := os.Stat(a.exe + ".old"); err == nil {
				t.Error("the program file set aside was left behind")
			}
		})
	}
}
