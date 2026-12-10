// MPRP: shows what a video player (any of the players listed in the README) is playing as a Discord Rich Presence. Runs
// from the tray on Windows and in the background on macOS and Linux; the settings are a small local web page opened in
// an app-style window.
//
// Where things are: app.go starts and stops the program, api.go answers the settings window, update.go checks for
// and installs new versions, tray.go is the tray / menu bar icon, accounts.go with plex.go, stremio.go and
// jellyfin.go are the sign-ins, logger.go is the log file.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CptPakundo/MPRP/internal/artwork"
	"github.com/CptPakundo/MPRP/internal/conns"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/store"
	"github.com/CptPakundo/MPRP/internal/updater"
	"github.com/CptPakundo/MPRP/internal/winsys"
)

// version is set at build time (-ldflags "-X main.version=...").
var version = "0.9.70"

const preferredPort = 47654

// Limits of the running-copy ping and hand-over requests (pingExisting, handOver).
const (
	// pingTimeout is how long the ping of a running copy may take.
	pingTimeout = 1500 * time.Millisecond
	// pingBodyLimit is how many bytes of the ping answer are read.
	pingBodyLimit = 4096
	// handOverTimeout is how long asking the running copy to show its window may take.
	handOverTimeout = 3 * time.Second
)

// startMode is how this copy was started: main's flags. detach (macOS) reads it before run.
type startMode struct {
	background   bool // --background: started at login (or by an update that installed itself); a second start leaves quietly
	afterUpdate  bool // --after-update: started by the copy that installed this version, which waits for ipc.json
	updateFailed bool // --update-failed: the version before, back because the update did not start
	serve        bool // --serve (macOS): the detached copy that does the work (see detach in launch_darwin.go)
}

// updating: this start is part of an update's hand-over (either side of it).
func (m startMode) updating() bool { return m.afterUpdate || m.updateFailed }

// parseArgs reads the command line (pure). home is --home's folder, a data folder of its own as MPRP_HOME gives
// (Windows run-at-login passes it this way); setHome says --home was given (the last one counts). showVersion is
// --version, which ends the reading: the arguments after it are not read.
func parseArgs(args []string) (m startMode, home string, setHome, showVersion bool) {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--home":
			if i+1 < len(args) {
				home, setHome = args[i+1], true
				i++
			}
		case "--background":
			m.background = true
		case "--after-update":
			m.afterUpdate = true
		case "--update-failed":
			m.updateFailed = true
		case "--serve":
			m.serve = true
		case "--version":
			return m, home, setHome, true
		}
	}
	return m, home, setHome, false
}

func main() {
	core.AdoptFormerEnv() // before anything reads the environment: the former version may have started this copy
	artwork.SetVersion(version)
	m, home, setHome, showVersion := parseArgs(os.Args[1:])
	if setHome {
		os.Setenv("MPRP_HOME", home)
	}
	if showVersion {
		fmt.Println(version)
		return
	}
	// every web request to another computer is counted by host for the Privacy tab's Recent connections
	http.DefaultTransport = conns.Wrap(http.DefaultTransport)
	prepareSystem()
	if detach(m) {
		return
	}
	if v := os.Getenv("MPRP_UPDATE_API"); v != "" { // tests and self-hosted mirrors
		updater.APIBase = strings.TrimRight(v, "/")
		updater.WebBase = updater.APIBase
	}
	// on macOS the program runs beside the app's event loop, which needs the main thread (menu bar icon, window)
	winsys.RunMain(func() {
		defer func() {
			if p := recover(); p != nil {
				crash(fmt.Sprint(p))
				os.Exit(1)
			}
		}()
		if err := run(m); err != nil {
			crash(err.Error())
			os.Exit(1)
		}
	})
}

// crash writes why the program ended to mprp-crash.log in the data folder; in the temporary folder only when there is no
// data folder to write to.
func crash(msg string) {
	for _, dir := range []string{store.DataDir(), os.TempDir()} {
		f, err := os.OpenFile(filepath.Join(dir, "mprp-crash.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(f, "%s %s\n", time.Now().UTC().Format(time.RFC3339), msg)
			f.Close()
			return
		}
	}
}

// ipcInfo is ipc.json: how a second copy (and the tests) reach the running one.
type ipcInfo struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
	Pid   int    `json:"pid"`
}

// pingExisting finds a running copy of the program (nil when there is none).
func pingExisting(ipcFile string) *ipcInfo {
	raw, err := os.ReadFile(ipcFile)
	if err != nil {
		return nil
	}
	var info ipcInfo
	if json.Unmarshal(raw, &info) != nil || info.Port == 0 {
		return nil
	}
	c := &http.Client{Timeout: pingTimeout}
	res, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/ping", info.Port))
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var p struct {
		App string `json:"app"`
		Pid int    `json:"pid"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, pingBodyLimit)).Decode(&p) != nil || !isOurApp(p.App) {
		return nil
	}
	// A file left by a copy that crashed can name a port that another copy (one with its own data folder) answers on
	// now: that is not ours to hand over to.
	if p.Pid != 0 && info.Pid != 0 && p.Pid != info.Pid {
		return nil
	}
	return &info
}

// handOver asks the running copy to show its window; a quiet start (--background: at login) just leaves.
func handOver(other *ipcInfo, quiet bool) {
	if quiet {
		return
	}
	// this start was made by the user and may take the foreground; the running copy may not unless we allow it
	winsys.AllowForeground(other.Pid)
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/open", other.Port), strings.NewReader("{}"))
	req.Header.Set("X-Token", other.Token)
	c := &http.Client{Timeout: handOverTimeout}
	if res, err := c.Do(req); err == nil {
		res.Body.Close()
	}
}

// windowURL is the address the settings window is opened with: code is a one-time code of the server (NewCode).
func windowURL(port int, code string) string {
	return fmt.Sprintf("http://127.0.0.1:%d/?c=%s", port, code)
}

// applyMu makes "read the saved settings, hand them to the engine" one step: two saves at once (the window and the
// tray, or a sign-in finishing) could otherwise leave the engine on the older of the two.
var applyMu sync.Mutex

// applySettings gives the engine the settings as saved now.
func applySettings(st *store.Store, eng *engine.Engine) {
	applyMu.Lock()
	defer applyMu.Unlock()
	eng.ApplySettings(st.Config())
}

// isOurApp says whether the app name a local server gave (/api/ping) is this program's, under its current name or
// its former one: a copy of the former version that still runs is another copy of this program.
func isOurApp(name string) bool { return name == core.Name || name == core.FormerName }

// chooseDataDir picks the data folder at the start: dir, the folder of the program's name, unless only the former
// name's folder (former; "" for a copy with a data folder of its own) is there (with both there, dir is used; during
// an update formerIPC then lets the old copy see this one in either). Then:
//   - after an update (updating), the former version that started this copy watches ipc.json in that folder to see
//     that this copy came up, so the folder is used where it is this time and moved at a later start;
//   - when a copy that uses it still runs (ping finds it), that copy is given back (other), to be shown as for any
//     second start, and nothing is moved;
//   - otherwise it is moved (or copied) to dir, and note says so for the log.
func chooseDataDir(dir, former string, updating bool, ping func(ipcFile string) *ipcInfo) (use string, other *ipcInfo, note string) {
	if former == "" {
		return dir, nil, ""
	}
	if _, err := os.Stat(dir); err == nil {
		return dir, nil, ""
	}
	if fi, err := os.Stat(former); err != nil || !fi.IsDir() {
		return dir, nil, ""
	}
	if updating {
		return former, nil, "The data folder " + former + " is used where it is during the update; a later start moves it to " + dir + "."
	}
	if o := ping(filepath.Join(former, "ipc.json")); o != nil {
		return dir, o, ""
	}
	use, note = store.MoveFormerData(former, dir)
	return use, nil, note
}

// formerIPC is a second place for ipc.json during an update ("": none). The copy that started this one watches ipc.json
// in its own data folder to see that this copy came up, and that may be the former name's folder although this copy
// uses the new one: a copy of the former version that runs again after a downgrade made that folder anew. So while
// both folders are there, ipc.json is written to both; whichever the old copy watches, it sees this one, and an
// update from a version of the new name (which watches the new folder) is not mistaken either.
func formerIPC(use, former string, updating bool) string {
	if !updating || former == "" || use == former {
		return ""
	}
	if fi, err := os.Stat(former); err != nil || !fi.IsDir() {
		return ""
	}
	return filepath.Join(former, "ipc.json")
}
