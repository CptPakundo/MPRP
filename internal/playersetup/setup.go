// Package playersetup is "Set up the player connection": it switches on what each player needs to be read (the web
// interface of MPC-HC and MPC-BE in the registry and their ini files, input-ipc-server in mpv.conf, VLC's web interface
// in vlcrc, IINA's mpv option), closing and reopening the players that rewrite their settings on exit, and it lists the
// running players for diagnostics. It is the only code that closes other programs and writes their settings.
package playersetup

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CptPakundo/MPRP/internal/proc"
)

// isWindows is true on Windows, isMac on macOS.
const (
	isWindows = runtime.GOOS == "windows"
	isMac     = runtime.GOOS == "darwin"
)

// When the players are closed for the setup, they are looked at every closeCheckStep; the polite request gets
// closeGraceWait to take effect before the players are forced, which gets closeForceWait.
const (
	closeCheckStep = 500 * time.Millisecond
	closeGraceWait = 10 * time.Second
	closeForceWait = 3 * time.Second
)

// Request is what SetUp is asked to do, from the settings: the port MPC-HC and MPC-BE answer on, whether open players
// may be closed for a moment, the IPC name for mpv (empty skips mpv), VLC's web interface port and password (used
// unless VLC already has its own), and IINA's connection (macOS).
type Request struct {
	Port        int
	MayClose    bool
	MpvPipe     string
	VlcPort     int
	VlcPassword string
	IinaPipe    string
}

// Result is the answer of SetUp.
type Result struct {
	OK         bool     `json:"ok"`
	NeedsClose bool     `json:"needsClose,omitempty"`
	Message    string   `json:"message"`
	Edited     []string `json:"edited,omitempty"`
	MpvPipe    string   `json:"mpvPipe,omitempty"` // the IPC name mpv is set up with (may be one the user chose earlier)
	// VLC's web interface as set up (or as the user had it): the caller keeps them in the settings. The password is
	// never sent to the window.
	VlcPort     int    `json:"vlcPort,omitempty"`
	VlcPassword string `json:"-"`
	// IinaPipe is the connection IINA is set up with (macOS; may be one the user chose earlier).
	IinaPipe string `json:"iinaPipe,omitempty"`
	// SettingsChanged tells the window that settings were taken over (it reloads them).
	SettingsChanged bool `json:"settingsChanged,omitempty"`
}

// setupLock lets one player setup run at a time (Windows and the other systems alike).
var setupLock sync.Mutex

// SetUp switches the web interface of MPC-HC and MPC-BE on (whichever is installed), sets mpv up to accept our
// connection (r.MpvPipe; empty skips mpv) and switches VLC's web interface on (r.VlcPort, r.VlcPassword: used unless
// VLC already has its own). MPC-HC, MPC-BE and VLC rewrite their settings when they exit, so they have to be closed
// while those change (VLC only when something changes); without r.MayClose the caller is told (needsClose) and can ask
// the user. mpv is never closed: it reads mpv.conf when it next starts. MPC-QT needs nothing. On macOS and Linux,
// setUpUnix does the same for the players there (r.IinaPipe: IINA's connection on macOS).
//
// The steps run in this order: look for the running players, close them, set up MPC-HC and MPC-BE, reopen them, set
// up mpv, set up VLC (and reopen it), and word the result.
func SetUp(r Request) Result {
	// A double click sends two requests: a second setup would close and reopen the players again and write the same
	// files at the same time.
	if !setupLock.TryLock() {
		return Result{Message: "Player setup is already running. Wait a moment and look at the result."}
	}
	defer setupLock.Unlock()
	if !isWindows {
		return setUpUnix(r)
	}
	exes := runningPlayers()
	others := runningExes(otherPlayers)
	vlcAt := findVlc(others)
	closeVlc := vlcAt.decideClose()
	if (len(exes) > 0 || closeVlc) && !r.MayClose {
		return Result{NeedsClose: true, Message: openPlayersMessage(len(exes) > 0, closeVlc)}
	}
	closePlayers(exes, &vlcAt)
	mpc := setUpMpcFamily(exes, r.Port)
	reopenPlayers(exes)

	// MPC-QT needs nothing (its own connection is always on); mpv needs input-ipc-server in mpv.conf
	mpv, qtFound := setUpMpv(others, r.MpvPipe)
	edited := mpc.edited
	if mpv.Edited != "" {
		edited = append(edited, mpv.Edited)
	}

	// VLC needs its web interface on (extraintf=http) with a password, in the vlcrc it reads
	vlc := setUpVlc(vlcAt, r.VlcPort, r.VlcPassword, func(exes []string) {
		for _, e := range exes {
			startDetached(e) // each program that was closed
		}
	})
	if vlc.Edited != "" {
		edited = append(edited, vlc.Edited)
	}

	message, ok := describeSetup(r.Port, mpc, len(exes) > 0, mpv, vlc, qtFound)
	return Result{OK: ok, Message: message, Edited: edited, MpvPipe: mpv.Using, VlcPort: vlc.Port, VlcPassword: vlc.Password}
}

// vlcSpot is the VLC found on this PC before the setup: its running programs, the vlcrc it reads and that file's text.
type vlcSpot struct {
	exes []string
	file string // "" when there is no vlcrc to set up
	text string
}

// read loads the vlcrc's text again (VLC may have saved its settings on the way out).
func (v *vlcSpot) read() {
	if b, err := os.ReadFile(v.file); err == nil {
		v.text = string(b)
	}
}

// mustClose reports whether VLC has to be closed for the setup: its vlcrc has to change and VLC is running (it
// rewrites vlcrc when it exits).
func (v vlcSpot) mustClose() bool { return v.file != "" && !vlcReady(v.text) && len(v.exes) > 0 }

// decideClose settles, before anything is closed, whether VLC is closed for the setup (mustClose). A VLC that need not
// be closed is left alone: its programs are dropped, so the setup neither closes nor reopens it.
func (v *vlcSpot) decideClose() bool {
	if !v.mustClose() {
		v.exes = nil
		return false
	}
	return true
}

// findVlc looks for VLC among the running programs: where they run from tells which vlcrc it reads.
func findVlc(others []string) vlcSpot {
	var v vlcSpot
	var vlcDirs []string
	for _, e := range others {
		if vlcPlayer.belongs(e) {
			v.exes = append(v.exes, e)
			vlcDirs = append(vlcDirs, filepath.Dir(e))
		}
	}
	vlcPaths, vlcPresent := vlcConfPaths(vlcDirs)
	if vlcPresent && len(vlcPaths) > 0 {
		v.file = vlcPaths[0]
		v.read()
	}
	return v
}

// openPlayersMessage is what the caller is told when the players have to be closed first.
func openPlayersMessage(mpcOpen, vlcOpen bool) string {
	var open []string
	if mpcOpen {
		open = append(open, "MPC-HC or MPC-BE")
	}
	if vlcOpen {
		open = append(open, "VLC")
	}
	if len(open) > 1 {
		return strings.Join(open, " and ") + " are open and have to be closed for a moment (they will reopen)."
	}
	return strings.Join(open, " and ") + " is open and has to be closed for a moment (it will reopen)."
}

// closePlayers closes the running MPC-HC/MPC-BE (exes) and the VLC that is to be reopened (vlc.exes, empty when VLC is
// left alone), first politely, then by force; VLC's settings are read again once it is gone.
func closePlayers(exes []string, vlc *vlcSpot) {
	if len(exes) > 0 || len(vlc.exes) > 0 {
		var procs []string
		if len(exes) > 0 {
			for _, p := range players {
				procs = append(procs, p.procs()...)
			}
		}
		if len(vlc.exes) > 0 {
			procs = append(procs, vlcPlayer.procs()...)
		}
		for _, n := range procs {
			proc.Run("taskkill", "/IM", n+".exe")
		}
		stillOpen := func() bool {
			return len(runningPlayers()) > 0 || (len(vlc.exes) > 0 && len(runningExes([]player{vlcPlayer})) > 0)
		}
		// The players write their settings while they exit, so a slow exit gets time before it is forced.
		if !waitUntilGone(stillOpen, closeCheckStep, closeGraceWait) {
			for _, n := range procs {
				proc.Run("taskkill", "/F", "/IM", n+".exe")
			}
			waitUntilGone(stillOpen, closeCheckStep, closeForceWait)
		}
		if len(vlc.exes) > 0 {
			vlc.read() // VLC may have saved its settings on the way out
		}
	}
}

// waitUntilGone checks every step whether stillOpen has become false and gives up after limit. It reports whether the
// players are gone. The first check comes at once, so players that are gone already cost no time.
func waitUntilGone(stillOpen func() bool, step, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for {
		if !stillOpen() {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(step)
	}
}

// mpcSetup is what switching the MPC-HC and MPC-BE web interfaces on did.
type mpcSetup struct {
	ok     bool
	edited []string // the .ini files that were changed
	done   []string // the players found
	locked bool     // a web interface we switched on answers this PC only
}

// setUpMpcFamily switches the web interface of MPC-HC and MPC-BE on, in the registry and in every .ini file found.
func setUpMpcFamily(exes []string, port int) mpcSetup {
	prt := strconv.Itoa(port)
	ok := true
	edited := []string{}
	var done []string
	locked := false // a web interface we switched on answers this PC only
	for _, p := range players {
		var running, dirs []string
		for _, e := range exes {
			if p.belongs(e) {
				running = append(running, e)
				dirs = append(dirs, filepath.Dir(e))
			}
		}
		inis := p.iniCandidates(dirs)
		present := p.installed(running, inis)
		if !p.always && !present {
			continue
		}
		// Switched on by us, the web interface only answers this PC: the players' default would also open it (a remote
		// control and file browser) to the whole network. A web interface the user had on already keeps their choice.
		wasOn := regDword(p.regKey, p.enableKey) == 1
		for _, f := range inis {
			if text, _, err := readIni(f); err == nil {
				if v, found := getIniValue(text, p.section, p.enableKey); found && v == "1" {
					wasOn = true
				}
			}
		}
		a := proc.Run("reg", "add", p.regKey, "/v", p.enableKey, "/t", "REG_DWORD", "/d", "1", "/f")
		b := proc.Run("reg", "add", p.regKey, "/v", p.portKey, "/t", "REG_DWORD", "/d", prt, "/f")
		ok = ok && a.OK && b.OK
		if !wasOn {
			if proc.Run("reg", "add", p.regKey, "/v", p.localKey, "/t", "REG_DWORD", "/d", "1", "/f").OK {
				locked = true
			} else {
				ok = false // switched on, but maybe for the whole network: the result must not read as all done
			}
		}
		for _, f := range inis {
			text, u16, err := readIni(f)
			if err != nil {
				continue
			}
			t := setIniValue(text, p.section, p.enableKey, "1")
			t = setIniValue(t, p.section, p.portKey, prt)
			if !wasOn {
				t = setIniValue(t, p.section, p.localKey, "1")
			}
			if writeIni(f, t, u16) == nil { // read-only install folder: the registry value still applies when no ini exists
				edited = append(edited, f)
			}
		}
		if present {
			done = append(done, p.name())
		}
	}
	return mpcSetup{ok: ok, edited: edited, done: done, locked: locked}
}

// startDetached opens a program again, visible and independent of this one.
func startDetached(exe string) {
	c := proc.DetachVisible(exec.Command(exe))
	if c.Start() == nil {
		_ = c.Process.Release()
	}
}

// reopenPlayers starts the MPC-HC/MPC-BE programs that were closed, once each.
func reopenPlayers(exes []string) {
	reopened := map[string]bool{}
	for _, e := range exes {
		if reopened[strings.ToLower(e)] {
			continue // two windows of one player: it is opened once
		}
		reopened[strings.ToLower(e)] = true
		startDetached(e)
	}
}

// setUpMpv sets mpv up (input-ipc-server in the mpv.conf it reads) and says whether MPC-QT, which needs nothing, is
// on this PC.
func setUpMpv(others []string, mpvPipe string) (mpv mpvResult, qtFound bool) {
	var mpvDirs []string
	for _, e := range others {
		if mpvPlayer.belongs(e) {
			mpvDirs = append(mpvDirs, filepath.Dir(e))
		} else if mpcQTPlayer.belongs(e) {
			qtFound = true
		}
	}
	if !qtFound {
		qtFound = mpcQTPlayer.installed(nil, nil) || dirExists(filepath.Join(os.Getenv("APPDATA"), "mpc-qt"))
	}
	return enableMpvIPC(mpvPipe, mpvDirs), qtFound
}

// setUpVlc switches VLC's web interface on in its vlcrc (when there is one), then reopens the VLC that was closed for
// it (v.exes; empty: VLC was left alone) with reopen: on Windows each closed program, on macOS the app once.
func setUpVlc(v vlcSpot, vlcPort int, vlcPassword string, reopen func(exes []string)) vlcResult {
	var vlc vlcResult
	if v.file != "" {
		vlc = enableVlcHTTP(v.file, v.text, vlcPort, vlcPassword)
		if vlc.Edited != "" {
			if len(v.exes) > 0 {
				vlc.Message += " VLC was reopened."
			} else {
				vlc.Message += " It takes effect the next time VLC starts."
			}
		}
		if len(v.exes) > 0 {
			reopen(v.exes)
		}
	}
	return vlc
}

// describeSetup words what was done, and whether all of it worked. mpcReopened: MPC-HC or MPC-BE was open and has been
// started again.
func describeSetup(port int, mpc mpcSetup, mpcReopened bool, mpv mpvResult, vlc vlcResult, qtFound bool) (message string, ok bool) {
	ok = mpc.ok
	done := mpc.done
	var parts []string
	if len(done) > 0 || (mpv.Message == "" && vlc.Message == "" && !qtFound) {
		if len(done) == 0 { // nothing found: the MPC-HC values were still written, as they always were
			done = append(done, players[0].name())
		}
		m := fmt.Sprintf("%s web interface switched on (port %d).", strings.Join(done, " and "), port)
		if mpc.locked {
			m = fmt.Sprintf("%s web interface switched on (port %d, for this PC only).", strings.Join(done, " and "), port)
		}
		if mpcReopened {
			m += " The player was reopened."
		}
		parts = append(parts, m)
	}
	if qtFound {
		parts = append(parts, "MPC-QT needs no setup.")
	}
	if mpv.Message != "" {
		parts = append(parts, mpv.Message)
		ok = ok && mpv.OK
	}
	if vlc.Message != "" {
		parts = append(parts, vlc.Message)
		ok = ok && vlc.OK
	}
	return strings.Join(parts, " "), ok
}
