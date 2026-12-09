package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/CptPakundo/MPRP/internal/assets"
	"github.com/CptPakundo/MPRP/internal/autostart"
	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/notify"
	"github.com/CptPakundo/MPRP/internal/server"
	"github.com/CptPakundo/MPRP/internal/store"
	"github.com/CptPakundo/MPRP/internal/updater"
	"github.com/CptPakundo/MPRP/internal/winsys"
)

// Waiting for the copy that holds the single-instance mutex (see run).
const (
	// singleInstanceWait is how long a start waits for the running copy to answer before it carries on regardless.
	singleInstanceWait = 10 * time.Second
	// singleInstancePoll is how often that wait asks again.
	singleInstancePoll = 250 * time.Millisecond
	// leftoverGrace is the time after proofWait (updateSys) that the clean-up after an update waits, so the copy that started
	// this one is gone before its leftovers are removed.
	leftoverGrace = 30 * time.Second
)

// app is the running program: the settings, the engine, the local server the window talks to, and the tray.
type app struct {
	st             *store.Store
	eng            *engine.Engine
	lg             *logger
	log            func(level slog.Level, msg string)
	exe            string // this program file, where the autostart entry and updates point (read with exePath)
	ipcFile        string
	ipcFormer      string // during an update, ipc.json also goes here (formerIPC; "": nowhere else)
	browserProfile string // the profile of the browser that shows the settings window
	token          string // the window's key to the local API (new each launch)
	srv            *server.Server

	plex     *plexAccount
	stremio  *stremioAccount
	jellyfin *jellyfinAccount
	upd      updates
	plan     startPlan // how this copy was started and what the start does because of it (planStart)
	windowTracker

	mu       sync.Mutex // guards tray, notifier and exe
	tray     *winsys.Tray
	notifier *notify.Notifier // Linux: the desktop notification service (made at the first notification)

	quitOnce sync.Once
	quitting atomic.Bool // quit has begun: an install that fails now must not bring the server's file or the engine back
	quitDone chan struct{}
}

// startFacts are what the start reads before it decides, each where run reads it.
type startFacts struct {
	marker   string // the automatic-update marker's version (updater.TakeAutoMarker removed it: "" none)
	failed   string // the version update-failed names (read only with --update-failed; "" none)
	firstRun bool   // config.json did not exist (read right after store.New)
}

// startPlan is what this start does because of how it was started, decided once (planStart).
type startPlan struct {
	mode       startMode
	autoFrom   string       // the version an automatic update came from ("" none)
	background bool         // start quietly: --background, or after an automatic update
	failed     string       // --update-failed: the version that did not start ("" unknown)
	rename     renameMoment // whenToRename
	firstRun   bool
}

// planStart decides the start (pure). An automatic update leaves a marker for the copy it starts: that copy starts
// quietly in the tray and says so once. A start without --after-update that finds one is a start by hand after that
// copy never got going: the marker is stale (taking it removed it), so a later update by hand is not taken for an
// automatic one.
func planStart(m startMode, f startFacts) startPlan {
	p := startPlan{mode: m, background: m.background, rename: whenToRename(m.afterUpdate, m.updateFailed), firstRun: f.firstRun}
	if m.afterUpdate {
		p.autoFrom = f.marker
	}
	if p.autoFrom != "" {
		p.background = true
	}
	if m.updateFailed {
		p.failed = f.failed
	}
	return p
}

// startLine is the start's first line in the log.
func (p startPlan) startLine(version string) string {
	msg := fmt.Sprintf("MPRP %s starting", version)
	if p.autoFrom != "" {
		msg += " after updating itself from " + p.autoFrom
	}
	if p.background {
		msg += " in the background"
	}
	return msg + "."
}

// failedLine is the warning of a start after an update that did not start ("": none).
func (p startPlan) failedLine(version string) string {
	if p.failed == "" {
		return ""
	}
	return "The update to " + p.failed + " did not start, so " + version + " is back. That version is not installed by itself again; a newer one will be."
}

// opensWindow says whether the start opens the settings window (openWindowSetting: "Show this window when I open the
// app"). An update installed from the window comes back with its window (and what's new in it), whatever the setting
// says: the window the user pressed Update in must not just vanish. An update that installed itself starts quietly
// (background).
func (p startPlan) opensWindow(openWindowSetting bool) bool {
	return p.firstRun || (!p.background && (openWindowSetting || p.mode.afterUpdate))
}

// writesWait: after an update nothing is written to config.json until ipc.json shows that this copy runs (writeEarly,
// announce).
func (p startPlan) writesWait() bool { return p.mode.afterUpdate }

// run starts the program as m says and returns once it has quit. Each step is a function below; the order of the steps
// is the order of the start's effects.
func run(m startMode) error {
	former := store.FormerDataDir()
	dir, other, moved := chooseDataDir(store.DataDir(), former, m.updating(), pingExisting)
	if other != nil {
		handOver(other, m.background) // a copy of the former version runs: it is the one to show
		return nil
	}
	st, err := store.New(dir)
	if err != nil {
		return err
	}
	if m.afterUpdate {
		st.HoldWrites() // config.json waits for ipc.json (announce releases it)
	}
	firstRun := st.FirstRun() // before the wait: another copy can write config.json meanwhile
	// Already running? Ask it to show its window and leave (a background start at login just leaves quietly).
	if other := waitForRunningCopy(st); other != nil {
		handOver(other, m.background)
		return nil
	}
	a, err := newApp(st, dir, former, m)
	if err != nil {
		return err
	}
	defer a.lg.close()
	// read after the wait: a second start that hands over must not take the marker
	f := startFacts{marker: updater.TakeAutoMarker(st.Dir), firstRun: firstRun}
	if m.updateFailed {
		f.failed = updater.FailedVersion(st.Dir)
	}
	a.plan = planStart(m, f)
	a.logStart(moved)
	a.tidyUp()
	a.writeEarly(firstRun)
	port, err := a.serve()
	if err != nil {
		return err
	}
	a.announce(port, firstRun)
	a.log(slog.LevelInfo, fmt.Sprintf("Settings available at http://127.0.0.1:%d/", port))
	a.startServices()
	return a.waitForQuit()
}

// waitForRunningCopy finds a copy that runs already on this data folder (nil: none, or it did not answer in time).
// The named mutex closes the race of two copies starting at the same moment. Its holder may not answer yet: it is
// still starting (ipc.json is written once its server listens; a start at login can take seconds), or, after an
// update, the old copy is still on its way out. So wait for it.
func waitForRunningCopy(st *store.Store) *ipcInfo {
	ipcFile := st.IPCPath()
	deadline := time.Now().Add(singleInstanceWait)
	for !winsys.AcquireSingleInstance(st.Dir) {
		if other := pingExisting(ipcFile); other != nil {
			return other
		}
		if time.Now().After(deadline) {
			break // the holder is not answering: carry on rather than lock the user out
		}
		time.Sleep(singleInstancePoll)
	}
	return pingExisting(ipcFile)
}

// newApp makes the app value: the program file, the log, the window's key; the start counts as busy (no update
// installs itself right after it).
func newApp(st *store.Store, dir, former string, m startMode) (*app, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	lg := newLogger(st.LogPath())
	st.Log = lg.log
	a := &app{st: st, lg: lg, log: lg.log, exe: exe, ipcFile: st.IPCPath(), ipcFormer: formerIPC(dir, former, m.updating()), browserProfile: filepath.Join(st.Dir, "window"),
		token: server.NewToken(), quitDone: make(chan struct{})}
	a.busy()
	return a, nil
}

// logStart writes the start's first lines: how it started, the data folder it moved (moved; "": none), and the update
// that did not start.
func (a *app) logStart(moved string) {
	a.log(slog.LevelInfo, a.plan.startLine(version))
	if moved != "" {
		a.log(slog.LevelInfo, moved)
	}
	if line := a.plan.failedLine(version); line != "" {
		a.log(slog.LevelWarn, line)
	}
}

// tidyUp clears what came before this start: the update's leftovers and the program file's former name (at the moment
// whenToRename gives), and a window browser left behind by a crash. The program file's path (exePath) is read after it.
func (a *app) tidyUp() {
	switch a.plan.rename {
	case renameAfterHandOver:
		// The copy that started this one keeps the old program file until this one has shown that it runs, to put it
		// back otherwise. So the leftovers go a little later, once that copy is gone, and only then may the program
		// file get the program's name.
		engine.Go(a.log, "The clean-up after the update", func() {
			time.Sleep(a.upd.system().proofWait + leftoverGrace)
			a.afterHandOver()
		})
	case renameAtStart:
		a.followName()
		updater.CleanupOld(a.exePath())
	default:
		updater.CleanupOld(a.exePath())
	}
	winsys.CloseWindowBrowser(a.browserProfile) // a window browser left behind by a crash
}

// serve makes the engine and the sign-ins and starts the local server the window talks to; it returns its port.
func (a *app) serve() (int, error) {
	st := a.st
	a.eng = engine.New(st.Config(), engine.Options{Log: a.log, CacheFile: st.CachePath(), Version: version, StatsFile: st.StatsPath(),
		MayRest: func() bool { return a.windows.Load() == 0 }, OnRest: winsys.TrimMemory})
	a.plex = &plexAccount{st: st, eng: a.eng, log: a.log}
	a.stremio = &stremioAccount{st: st, eng: a.eng, log: a.log}
	a.jellyfin = &jellyfinAccount{st: st, eng: a.eng, log: a.log}

	a.srv = server.New(server.Options{Token: a.token, Page: assets.UI, CSS: assets.CSS, JS: assets.JS, Icon: assets.Icon, IconPNG: logoPNG(), Handlers: a.handlers(), Version: version,
		OnWindow: func(open bool) {
			if open {
				a.windowOpened()
			} else {
				a.windowClosed()
			}
		}})
	return a.srv.Listen(preferredPort)
}

// startServices starts what runs once this copy has announced itself: the Plex sign-in renewal, the tray and the
// start's notices, the run-at-login entry, Show on Discord, the window and the update checks.
func (a *app) startServices() {
	st := a.st
	// renews a 7-day Plex token (plexJwt) in time; nothing otherwise (it saves the new token: so only once this copy
	// has shown that it runs, see announce)
	engine.Go(a.log, "The Plex sign-in renewal", func() { a.plex.keepFresh(context.Background(), 0) })

	t := a.startTray()
	a.mu.Lock()
	a.tray = t
	a.mu.Unlock()
	if a.plan.failed != "" {
		a.notify("MPRP could not update to "+a.plan.failed, "The new version did not start, so "+version+" is back.")
	}
	if a.plan.autoFrom != "" {
		if !a.notify("MPRP updated to "+version, "Installed by itself (you had "+a.plan.autoFrom+"). Click here to see what's new.") {
			a.log(slog.LevelInfo, "No notice of the automatic update was shown (no notifications here).")
		}
	}

	// The registry is the source of truth for "start with Windows"; keep its path pointing at this copy of the program.
	// An entry of the program's former name is carried over first (it does nothing when there is none). The path is
	// read once, here: after tidyUp, which may have renamed the program file.
	exe := a.exePath()
	engine.Go(a.log, "The run-at-login entry", func() {
		if note := autostart.Migrate(exe); note != "" {
			a.log(slog.LevelInfo, note)
		}
		if st.App().AutoStart {
			autostart.Refresh(exe)
		}
	})
	if st.App().StartPresence {
		a.eng.Start()
	}
	if a.plan.opensWindow(st.App().OpenWindow) {
		a.openWindow()
	}
	a.scheduleUpdateChecks()
}

// waitForQuit waits until the program quits (the window's or the tray's Quit, or a signal), then closes the server.
func (a *app) waitForQuit() error {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case <-sig:
		a.quit()
		<-a.quitDone
	case <-a.quitDone:
	}
	a.srv.Close()
	return nil
}

// afterHandOver is the clean-up once an update's hand-over is over: the old copy has left, or can no longer put its
// own file back. The update's leftovers go, then the program file gets the program's name if it still has the former
// one (followName).
func (a *app) afterHandOver() {
	updater.CleanupOld(a.exePath())
	_ = os.Remove(filepath.Join(a.st.Dir, updater.FailedMarker))
	a.followName()
}

// exePath is the program file (exe).
func (a *app) exePath() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.exe
}

func (a *app) setExe(p string) {
	a.mu.Lock()
	a.exe = p
	a.mu.Unlock()
}

func (a *app) getTray() *winsys.Tray {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tray
}

// The start's own changes to config.json (startWrites) are made before this copy announces itself (writeIPC), except
// after an update: every write encrypts the sign-ins (on Windows), and if this copy does not show in time that it runs,
// the version before is put back and starts again on the same file, and may not read them (a version from before the
// encryption would take the encrypted text for its tokens). So after an update nothing is written until then, and run
// holds the writes (Store.HoldWrites) so that one made too early fails instead.
func (a *app) writeEarly(firstRun bool) {
	if !a.plan.writesWait() {
		a.startWrites(firstRun)
	}
}

// announce writes ipc.json, which shows that this copy runs, then lets config.json be written (Store.ReleaseWrites)
// and makes the writes that waited for it (writeEarly).
func (a *app) announce(port int, firstRun bool) {
	a.writeIPC(port)
	a.st.ReleaseWrites()
	if a.plan.writesWait() {
		a.startWrites(firstRun)
	}
}

// startWrites are the changes the start makes to config.json: the welcome card marked as seen for an install from
// before it, and the old Fix a match lines written as fixes. With the engine running already (after an update) it is
// given the fixes.
func (a *app) startWrites(firstRun bool) {
	st := a.st
	if !firstRun && !st.App().WelcomeSeen {
		// an install that existed before the welcome card was added has no need of it
		if err := st.ChangeApp(func(s *store.App) { s.WelcomeSeen = true }); err != nil {
			a.log(slog.LevelWarn, "Could not mark the welcome card as seen ("+err.Error()+"): it may show once.")
		}
	}
	if n, wrote, err := st.MigrateMatchFixes(); err != nil {
		a.log(slog.LevelWarn, "Could not save the Fix a match lines as fixes ("+err.Error()+"); they still act as before.")
	} else if wrote {
		a.log(slog.LevelInfo, fmt.Sprintf("Fix a match: the artworkAliases and artworkOverrides lines became fixes (titles: %d). The old lines stay in the settings file.", n))
		// the engine (running already after an update) drops the old lines, also when none of them could be kept
		if a.eng != nil {
			applySettings(st, a.eng)
		}
	}
}

func (a *app) writeIPC(port int) {
	b, _ := json.Marshal(ipcInfo{Port: port, Token: a.token, Pid: os.Getpid()})
	for _, f := range a.ipcFiles() {
		// in one step: a second start that reads the file meanwhile must not find half of it and take it for "none running"
		tmp := f + ".tmp"
		if os.WriteFile(tmp, b, 0o600) != nil || os.Rename(tmp, f) != nil {
			_ = os.Remove(tmp)
			if err := os.WriteFile(f, b, 0o600); err != nil {
				a.log(slog.LevelWarn, "Could not write "+filepath.Base(f)+" ("+err.Error()+"): a second start will not find this copy.")
			}
		}
	}
}

// ipcFiles are the places of ipc.json: the data folder's, and during an update maybe a second one (formerIPC).
func (a *app) ipcFiles() []string {
	if a.ipcFormer != "" {
		return []string{a.ipcFile, a.ipcFormer}
	}
	return []string{a.ipcFile}
}

// removeIPCFiles deletes ipc.json from every place writeIPC wrote it.
func (a *app) removeIPCFiles() {
	for _, f := range a.ipcFiles() {
		_ = removeIPC(f)
	}
}

// ipcRemoveRetry is how long removeIPC waits between two tries.
const ipcRemoveRetry = 50 * time.Millisecond

// ipcRemoveWait is how long removeIPC keeps trying.
var ipcRemoveWait = time.Second

// removeIPC deletes ipc.json. On Windows a file another process has open for reading cannot be deleted, so it is
// tried again every ipcRemoveRetry for up to ipcRemoveWait; a file that is already gone counts as removed.
func removeIPC(path string) error {
	deadline := time.Now().Add(ipcRemoveWait)
	for {
		err := os.Remove(path)
		if err == nil || os.IsNotExist(err) {
			return nil
		}
		if time.Now().After(deadline) {
			return err
		}
		time.Sleep(ipcRemoveRetry)
	}
}

// quit shuts the program down once (the window's Quit, the tray's Quit, or a signal).
func (a *app) quit() {
	a.quitOnce.Do(func() {
		a.quitting.Store(true)
		// as engine.Go does, but quitDone closes once Safe has logged a crash: the program exits then too, with the line
		go func() {
			defer close(a.quitDone)
			engine.Safe(a.log, "Quitting", func() {
				a.upd.swapping.Lock() // an update that swaps the program file finishes first, or puts it back
				a.upd.swapping.Unlock()
				a.srv.Close() // ends the page's keep-alive connection, so an open window closes right away
				// the port and token are gone with the server: a new copy must not find them while this one winds down
				a.removeIPCFiles()
				winsys.StopWindowIcon()
				winsys.CloseWindowBrowser(a.browserProfile) // and no browser is left running for it
				for _, acc := range a.accounts() {
					acc.StopWaiting()
				}
				a.eng.Stop()
				a.getTray().Close()
				a.getNotifier().Close()
				a.log(slog.LevelInfo, "Quit.")
			})
		}()
	})
}
