package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/proc"
	"github.com/CptPakundo/MPRP/internal/store"
	"github.com/CptPakundo/MPRP/internal/updater"
	"github.com/CptPakundo/MPRP/internal/winsys"
)

// updates is what the program knows about newer versions, and what it does about them.
type updates struct {
	mu       sync.Mutex
	last     *updater.Info // the last check's answer
	next     time.Time     // when the next check by itself is due (wall clock; zero: now)
	notified string        // the newest version the user was told about (once per version per run)
	// installing: the program file is being replaced (an install) or renamed (followName); each takes it with
	// CompareAndSwap
	installing atomic.Bool
	auto       atomic.Bool  // an automatic install waits for a quiet moment
	busyUntil  atomic.Int64 // until then (Unix nanoseconds) no update installs itself: see updateSys.settle
	sys        *updateSys   // nil: systemUpdate (see system)
}

// updateSys is what the update code asks of the system, and its waits (the same pattern as windowSys). Tests give an
// app one of their own (a.upd.sys); nil is systemUpdate.
type updateSys struct {
	start func(exe string, args ...string) (*os.Process, error) // starts a copy of the program, detached
	exit  func(code int)                                        // ends this copy

	// autoWait: an automatic install looks again for a quiet moment after this
	autoWait time.Duration
	// settle: after the start, or a window asked for, no update installs itself for this long. At the start the
	// players have not been asked yet, so nothing seems to play; and a window that is opening does not count as open
	// until its page has loaded. Without it an update found by the check at the start would restart the program
	// under a window that is just coming up, or under a video.
	settle time.Duration
	// handOverDelay: the old copy still serves this long after starting the new one, so the settings window gets the
	// answer to its install request
	handOverDelay time.Duration
	// proofWait: the new copy has this long to show that it runs (ipc.json). It starts in a second or two; a virus
	// scanner that reads a program file it has not seen before can add several.
	proofWait time.Duration
}

var systemUpdate = updateSys{start: startDetached, exit: os.Exit,
	autoWait: 2 * time.Minute, settle: 10 * time.Second, handOverDelay: 400 * time.Millisecond, proofWait: 30 * time.Second}

// system is what the update code asks of the system: the app's own (tests) or systemUpdate.
func (u *updates) system() *updateSys {
	if u.sys != nil {
		return u.sys
	}
	return &systemUpdate
}

func (u *updates) get() *updater.Info  { u.mu.Lock(); defer u.mu.Unlock(); return u.last }
func (u *updates) set(i *updater.Info) { u.mu.Lock(); u.last = i; u.mu.Unlock() }

// newer is the last check's answer when it found a newer version, else nil.
func (u *updates) newer() *updater.Info {
	if i := u.get(); i != nil && i.Newer {
		return i
	}
	return nil
}

// checkUpdates asks GitHub for a newer version: when the window asks (manual), or in the background while
// "Check for updates automatically" is on. A version found in the background is offered by an open settings window
// at once (its page asks for the state every second); with no window open, and when it will not install itself, it is
// announced once in a notification (see notify).
func (a *app) checkUpdates(manual bool) (*updater.Info, error) {
	s := a.st.App()
	if !manual && !(s.CheckUpdates && s.UpdateRepo != "") {
		return nil, nil
	}
	r, err := updater.Check(nil, s.UpdateRepo, version)
	a.upd.checked(time.Now(), err == nil)
	if err != nil {
		return nil, err
	}
	if !r.Newer {
		a.upd.set(nil)
		return r, nil
	}
	a.upd.set(r)
	a.log(slog.LevelInfo, fmt.Sprintf("Update available: %s (you have %s).", r.Latest, version))
	if a.autoInstall() || manual || a.windows.Load() > 0 {
		// installed by itself at a quiet moment (it says so afterwards instead), or the window says it
		return r, nil
	}
	if a.upd.firstNotice(r.Latest) {
		if a.notify("MPRP "+r.Latest+" is available", "You have "+version+". Click here to see what's new and install it.") {
			a.log(slog.LevelInfo, "Showed an update notice.")
		} else {
			a.log(slog.LevelWarn, "The update notice was not shown (no notifications here, or the system refused it).")
		}
	}
	return r, nil
}

// firstNotice says whether the user was not told about version latest yet in this run, and books it as told.
func (u *updates) firstNotice(latest string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	first := u.notified != latest
	u.notified = latest
	return first
}

// quietMoment: nothing is shown on Discord (nothing plays, or a pause was cleared) and no settings window is open,
// so restarting into a new version interrupts nobody.
func quietMoment(windows int32, s engine.Status) bool {
	return windows == 0 && (s.NowPlaying == nil || s.PauseCleared)
}

// busy makes the next settle (updateSys) no quiet moment.
func (a *app) busy() { a.upd.busyUntil.Store(time.Now().Add(a.upd.system().settle).UnixNano()) }

// settleLeft is how much of that time is left (zero or less: none).
func (a *app) settleLeft() time.Duration { return time.Until(time.Unix(0, a.upd.busyUntil.Load())) }

// autoEnabled says whether the update i installs itself: "Check for updates automatically" and "Install updates
// automatically" are on (s), i is a newer version the program can install, and it is not the version failed (the
// one that was installed and did not start, failedVersion: it is not tried by itself again).
func autoEnabled(s store.App, i *updater.Info, failed string) bool {
	return s.CheckUpdates && s.AutoUpdate && i != nil && i.CanInstall && i.Latest != failed
}

// autoInstall installs a found update by itself, at the next quiet moment, when "Install updates automatically" is
// on (with checks on, and where the program can replace itself: Windows and Linux). It reports whether it will. It
// waits in the background, looking again every autoWait (updateSys); a failed install is left to the next check.
func (a *app) autoInstall() bool {
	enabled := func() bool { return autoEnabled(a.st.App(), a.upd.newer(), failedVersion(a.st.Dir)) }
	if !enabled() {
		return false
	}
	if !a.upd.auto.CompareAndSwap(false, true) {
		return true // already waiting
	}
	quiet := func() bool { return a.settleLeft() <= 0 && quietMoment(a.windows.Load(), a.eng.Status()) }
	engine.Go(a.log, "The automatic update", func() {
		defer a.upd.auto.Store(false)
		for {
			for !quiet() {
				wait := a.upd.system().autoWait
				if left := a.settleLeft(); left > 0 && left < wait {
					wait = left // the start is over sooner than the next look would be
				}
				time.Sleep(wait)
				if !enabled() {
					return // switched off meanwhile, or installed by hand
				}
			}
			i := a.upd.newer()
			if i == nil {
				return // gone meanwhile: a check found nothing newer, or the settings were restored
			}
			latest := i.Latest
			a.log(slog.LevelInfo, "Installing "+latest+" by itself (Install updates automatically is on).")
			marker := filepath.Join(a.st.Dir, autoMarker)
			if err := os.WriteFile(marker, []byte(version), 0o644); err != nil {
				a.log(slog.LevelWarn, "Could not leave the automatic-update marker ("+err.Error()+"): the new version starts with its window.")
			}
			err := a.installUpdate(quiet)
			if err == nil {
				return
			}
			_ = os.Remove(marker)
			if errors.Is(err, errNotQuiet) {
				a.log(slog.LevelInfo, "Something started while "+latest+" was downloaded: the update waits for the next quiet moment.")
				continue
			}
			a.log(slog.LevelWarn, "The automatic update to "+latest+" failed: "+err.Error()+" The next check tries again.")
			return
		}
	})
	return true
}

// autoMarker is the file an automatic update leaves for the new copy: it then starts in the background (no window)
// and says once that it was updated. It holds the version it was updated from.
const autoMarker = "auto-updated"

// takeAutoMarker reads and removes the marker; it returns the version updated from, or "".
func takeAutoMarker(dir string) string {
	p := filepath.Join(dir, autoMarker)
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	_ = os.Remove(p)
	return strings.TrimSpace(string(b))
}

const (
	// checkEvery is how often the program looks for a newer version while it runs. One small request: GitHub answers
	// "unchanged" to all but the first after a release.
	checkEvery = 6 * time.Hour
	// checkRetry is how long a check that failed (no network) waits for its next try.
	checkRetry = 30 * time.Minute
	// checkLook is how often the program looks at the clock for that. It reads the wall clock rather than counting
	// six hours itself: a timer does not count the same on every system while the computer sleeps, and a laptop that
	// sleeps most of the day would otherwise go days without a check.
	checkLook = 10 * time.Minute
)

// firstRetries are the waits before the check at the start is tried again: a copy started at login may have no
// network yet. A variable only because Go has no constant slices; nothing assigns it.
var firstRetries = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute}

// checked books a check that went out at now: the next one by itself is due checkEvery later, or checkRetry later
// when it failed.
func (u *updates) checked(now time.Time, ok bool) {
	wait := checkEvery
	if !ok {
		wait = checkRetry
	}
	u.mu.Lock()
	u.next = now.Round(0).Add(wait) // Round(0): the wall clock alone
	u.mu.Unlock()
}

// clockSlack is how much further away than checkEvery a booked check may be before the clock counts as set back.
const clockSlack = 2 * time.Hour

// due says whether a check by itself is due at now: none went out yet, its time has come, or the clock was set far
// back (the time booked is then further away than a wait can be; the two hours leave the end of summer time alone).
func (u *updates) due(now time.Time) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	now = now.Round(0)
	return !now.Before(u.next) || u.next.Sub(now) > checkEvery+clockSlack
}

// scheduleUpdateChecks looks for a new version as the program starts (an open window offers it as soon as it is
// known), then every six hours while it runs. The check at the start is tried again a few times when it fails.
func (a *app) scheduleUpdateChecks() {
	engine.Go(a.log, "The update check", func() {
		if err := tryCheck(func() error { _, err := a.checkUpdates(false); return err }, firstRetries, time.Sleep); err != nil {
			a.log(slog.LevelWarn, "Update check failed: "+err.Error())
		}
		for range time.Tick(checkLook) {
			if a.upd.due(time.Now()) {
				_, _ = a.checkUpdates(false)
			}
		}
	})
}

// tryCheck runs check, and again after each of waits while it fails; it gives the last error.
func tryCheck(check func() error, waits []time.Duration, sleep func(time.Duration)) error {
	err := check()
	for _, w := range waits {
		if err == nil {
			break
		}
		sleep(w)
		err = check()
	}
	return err
}

// errNotQuiet is installUpdate's answer when the moment stopped being quiet while the update was downloaded.
var errNotQuiet = errors.New("Something is being shown now.")

// installUpdate downloads the newer version, swaps it in and restarts into it. An update that installs itself passes
// quiet, which is asked again once the download is there (it can take minutes on a slow line): a status that went up
// meanwhile, or a window that was opened, is not interrupted (errNotQuiet). An install by hand passes nil.
func (a *app) installUpdate(quiet func() bool) error {
	if !a.upd.installing.CompareAndSwap(false, true) {
		return errors.New("An update is already being installed.")
	}
	// Only here is the install freed: on every error path. Once the new copy took over (swapAndStart), further installs
	// stay refused until this one exits.
	tookOver := false
	defer func() {
		if !tookOver {
			a.upd.installing.Store(false)
		}
	}()
	info := a.upd.get()
	if info == nil {
		var err error
		if info, err = a.checkUpdates(true); err != nil {
			return err
		}
	}
	if info == nil || !info.Newer {
		return errors.New("You already have the latest version.")
	}
	a.log(slog.LevelInfo, fmt.Sprintf("Downloading %s...", info.Latest))
	next, err := updater.Download(nil, info, a.exePath())
	if err != nil {
		return err
	}
	if quiet != nil && !quiet() {
		_ = os.Remove(next)
		return errNotQuiet
	}
	tookOver, err = a.swapAndStart(info, next, quiet != nil)
	return err
}

// swapAndStart puts the downloaded program file next in place of this one and starts it with --after-update; this copy
// then hands over to it (handOverTo; auto: the update installed itself). It reports whether the new copy took over.
// When it did not, this copy goes back to work (unless a quit began meanwhile) and the error says why.
func (a *app) swapAndStart(info *updater.Info, next string, auto bool) (tookOver bool, err error) {
	wasRunning := a.eng.Status().Running
	a.eng.Stop()
	a.log(slog.LevelInfo, "Update downloaded; restarting.")
	a.removeIPCFiles()
	// goOn puts this copy back to work when the new one cannot take over
	goOn := func() {
		if !a.quitting.Load() { // a quit that began meanwhile has closed the server and stopped the engine for good
			a.writeIPC(a.srv.Port())
			if wasRunning {
				a.eng.Start()
			}
		}
	}
	if err := updater.Swap(a.exePath(), next); err != nil {
		a.log(slog.LevelError, "Update failed: "+err.Error())
		goOn()
		return false, err
	}
	child, err := a.upd.system().start(a.exePath(), "--after-update")
	if err != nil {
		if rerr := updater.Restore(a.exePath()); rerr != nil {
			a.log(slog.LevelError, "The old version could not be put back: "+rerr.Error())
		}
		err = fmt.Errorf("The new version could not be started: %v", err)
		a.log(slog.LevelError, "Update failed: "+err.Error())
		goOn()
		return false, err
	}
	engine.Go(a.log, "The hand-over to the new version", func() { a.handOverTo(child, info.Latest, auto) })
	return true, nil
}

// startDetached starts the program file exe, detached, and gives its process (updateSys.start).
func startDetached(exe string, args ...string) (*os.Process, error) {
	c := proc.Detach(exec.Command(exe, args...))
	if err := c.Start(); err != nil {
		return nil, err
	}
	return c.Process, nil
}

// childGoneWait is how long a killed new copy gets to end before its program file is put back.
const childGoneWait = 5 * time.Second

// copyCameUpPoll is how often copyCameUp looks for ipc.json.
const copyCameUpPoll = 100 * time.Millisecond

// failedMarker is the file in the data folder that names a version that was installed and did not start. That
// version is not installed by itself again (a newer one is); an update that starts removes the file.
const failedMarker = "update-failed"

// failedVersion is the version failedMarker names, or "".
func failedVersion(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, failedMarker))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// handOverTo is the old copy's last task after an update: it gets out of the new copy's way, then waits until that
// copy has shown that it runs (it wrote ipc.json, which it does once its server listens and its tray icon is up) and
// only then leaves. A new version that ends at once, or never gets that far, would otherwise leave the user with a
// program that does not start any more, at this start and at every login. In that case the old program file is put
// back and started again, and the version is remembered so it is not installed by itself a second time.
func (a *app) handOverTo(child *os.Process, latest string, auto bool) {
	sys := a.upd.system()
	time.Sleep(sys.handOverDelay)
	if a.srv != nil {
		a.srv.Close() // the window closes; the port is free for the new copy
	}
	winsys.CloseWindowBrowser(a.browserProfile)
	a.getTray().Close()
	winsys.ReleaseSingleInstance() // the new copy waits for this
	leave := func(code int) {
		if a.lg != nil {
			a.lg.close()
		}
		sys.exit(code)
	}
	gone := make(chan struct{})
	go func() { _, _ = child.Wait(); close(gone) }()
	if copyCameUp(a.ipcFile, child.Pid, gone, sys.proofWait) {
		leave(0)
		return
	}
	a.log(slog.LevelError, "The new version "+latest+" did not start. Going back to "+version+".")
	_ = child.Kill() // it may hang instead of having ended; its file can only be moved once it is gone
	select {
	case <-gone:
	case <-time.After(childGoneWait):
	}
	if err := updater.Restore(a.exePath()); err != nil {
		a.log(slog.LevelError, "The old version could not be put back: "+err.Error())
		leave(1)
		return
	}
	if err := os.WriteFile(filepath.Join(a.st.Dir, failedMarker), []byte(latest), 0o644); err != nil {
		a.log(slog.LevelError, "Could not note that "+latest+" failed ("+err.Error()+"): the next check may offer it again.")
	}
	_ = os.Remove(filepath.Join(a.st.Dir, autoMarker))
	args := []string{"--update-failed"}
	if auto {
		args = append(args, "--background") // it updated itself in the background, so it comes back there
	}
	if _, err := sys.start(a.exePath(), args...); err != nil {
		a.log(slog.LevelError, "The old version is back in place but could not be started: "+err.Error())
		leave(1)
		return
	}
	leave(0)
}

// copyCameUp waits until the copy with process id pid has written ipc.json (true), or has ended or let limit pass
// without doing so (false).
func copyCameUp(ipcFile string, pid int, gone <-chan struct{}, limit time.Duration) bool {
	deadline := time.After(limit)
	tick := time.NewTicker(copyCameUpPoll)
	defer tick.Stop()
	up := func() bool {
		raw, err := os.ReadFile(ipcFile)
		var i ipcInfo
		return err == nil && json.Unmarshal(raw, &i) == nil && i.Pid == pid && i.Port != 0
	}
	for {
		if up() {
			return true
		}
		select {
		case <-gone:
			return up() // ended: it cannot come up any more
		case <-deadline:
			return false
		case <-tick.C:
		}
	}
}
