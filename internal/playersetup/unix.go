package playersetup

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/CptPakundo/MPRP/internal/pipe"
	"github.com/CptPakundo/MPRP/internal/proc"
)

// "Set up the player connection" on macOS and Linux. There is no MPC-HC or MPC-BE there. mpv gets input-ipc-server
// in its mpv.conf, as on Windows. On macOS, IINA gets the same mpv option in its own settings, and VLC its web
// interface in vlcrc (VLC is closed for a moment when that has to change, after the user agrees). On Linux, VLC and
// the other video players need nothing: they are read through MPRIS. MPC-QT needs nothing anywhere.

// iinaDomain is IINA's settings domain (its bundle identifier); vlcBundleID is VLC's, which "open -b" starts.
const (
	iinaDomain  = "com.colliderli.iina"
	vlcBundleID = "org.videolan.vlc"
)

// After VLC was asked to quit, it is looked at up to vlcQuitTries times, vlcQuitStep apart; one that is still open is
// killed and given vlcKillSettle to go.
const (
	vlcQuitTries  = 12
	vlcQuitStep   = 250 * time.Millisecond
	vlcKillSettle = time.Second
)

func setUpUnix(r Request) Result {
	home, _ := os.UserHomeDir()

	// VLC on macOS: find out first whether it has to be closed
	var vlcAt vlcSpot
	if isMac {
		vlcAt = findVlcMac(home)
	}
	if vlcAt.decideClose() {
		if !r.MayClose {
			return vlcNeedsCloseMac()
		}
		quitVlcMac(&vlcAt)
	}

	ok := true
	var parts, edited []string
	mpv := enableMpvIPC(r.MpvPipe, nil)
	if mpv.Message != "" {
		parts = append(parts, mpv.Message)
		ok = ok && mpv.OK
	}
	if mpv.Edited != "" {
		edited = append(edited, mpv.Edited)
	}

	var iina iinaResult
	if isMac {
		iina = enableIINA(home, r.IinaPipe)
		if iina.Message != "" {
			parts = append(parts, iina.Message)
			ok = ok && iina.OK
		}
		if iina.Edited {
			edited = append(edited, "IINA settings")
		}
	}

	var vlc vlcResult
	if vlcAt.file != "" {
		vlc = setUpVlc(vlcAt, r.VlcPort, r.VlcPassword, func([]string) { proc.Run("open", "-b", vlcBundleID) })
		if vlc.Edited != "" {
			edited = append(edited, vlc.Edited)
		}
		parts = append(parts, vlc.Message)
		ok = ok && vlc.OK
	}

	if !isMac {
		parts = append(parts, "VLC, Celluloid, Haruna, SMPlayer and the other video players that offer MPRIS need no setup.")
	} else if onPath("mpc-qt") || dirExists("/Applications/mpc-qt.app") {
		parts = append(parts, "MPC-QT needs no setup.")
	}
	if len(parts) == 0 {
		parts = append(parts, "No player that needs setting up was found (mpv, IINA or VLC).")
		ok = false
	}
	return Result{OK: ok, Message: strings.Join(parts, " "), Edited: edited, MpvPipe: mpv.Using,
		VlcPort: vlc.Port, VlcPassword: vlc.Password, IinaPipe: iina.Using}
}

// findVlcMac looks for VLC on this Mac: the vlcrc it reads (when VLC seems to be here) and its running programs.
func findVlcMac(home string) vlcSpot {
	var v vlcSpot
	if paths, present := vlcConfPathsMac(home); present {
		v.file = paths[0]
		v.read()
		v.exes = runningExes([]player{vlcPlayer})
	}
	return v
}

// vlcNeedsCloseMac is the answer on macOS while VLC has to be closed for the setup and the user has not agreed yet.
func vlcNeedsCloseMac() Result {
	return Result{NeedsClose: true, Message: openPlayersMessage(false, true)}
}

// quitVlcMac asks VLC to quit, kills it when it is still open after vlcQuitTries looks, and reads its vlcrc again.
func quitVlcMac(v *vlcSpot) {
	proc.Run("osascript", "-e", `tell application id "org.videolan.vlc" to quit`)
	for i := 0; i < vlcQuitTries && len(runningExes([]player{vlcPlayer})) > 0; i++ {
		time.Sleep(vlcQuitStep)
	}
	if len(runningExes([]player{vlcPlayer})) > 0 {
		proc.Run("pkill", "-x", "VLC")
		time.Sleep(vlcKillSettle)
	}
	v.read() // VLC may have saved its settings on the way out
}

// onPath reports whether a program is on PATH, or in Homebrew's folders: a program started from the Finder or at login
// has a short PATH that lacks them.
func onPath(name string) bool {
	if _, err := exec.LookPath(name); err == nil {
		return true
	}
	for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if st, err := os.Stat(filepath.Join(d, name)); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// mpvConfPathsUnix is where mpv reads mpv.conf on macOS and Linux ($XDG_CONFIG_HOME/mpv, else ~/.config/mpv).
func mpvConfPathsUnix(home string) (paths []string, present bool) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		if home == "" {
			return nil, false
		}
		base = filepath.Join(home, ".config")
	}
	dir := filepath.Join(base, "mpv")
	present = onPath("mpv") || dirExists(dir) || dirExists("/Applications/mpv.app") || len(runningExes([]player{mpvPlayer})) > 0
	return []string{filepath.Join(dir, "mpv.conf")}, present
}

// vlcConfPathsMac is where VLC for macOS keeps vlcrc.
func vlcConfPathsMac(home string) (paths []string, present bool) {
	if home == "" {
		return nil, false
	}
	dir := filepath.Join(home, "Library", "Preferences", "org.videolan.vlc")
	present = dirExists(dir) || dirExists("/Applications/VLC.app") || dirExists(filepath.Join(home, "Applications", "VLC.app"))
	return []string{filepath.Join(dir, "vlcrc")}, present
}

// iinaResult is what setting up IINA did.
type iinaResult struct {
	Message string // empty when IINA is not on this Mac
	Using   string // the connection IINA will offer
	Edited  bool
	OK      bool
}

// iinaSettings are the parts of IINA's settings that matter here.
type iinaSettings struct {
	Advanced bool       // "Enable advanced settings": without it IINA ignores its extra mpv options
	Options  [][]string // the extra mpv options, as name/value pairs
	Odd      bool       // a row that is not a name and a value: writing the list back would lose it
}

// readIINA reads IINA's settings from its exported property list.
func readIINA(export []byte) iinaSettings {
	var s iinaSettings
	v, err := ParsePlist(bytes.NewReader(export))
	if err != nil {
		return s
	}
	m, _ := v.(map[string]any)
	s.Advanced, _ = m["enableAdvancedSettings"].(bool)
	rows, _ := m["userOptions"].([]any)
	for _, r := range rows {
		cells, _ := r.([]any)
		var row []string
		for _, c := range cells {
			str, _ := c.(string)
			row = append(row, str)
		}
		if len(row) == 2 {
			s.Options = append(s.Options, row)
		} else {
			s.Odd = true
		}
	}
	return s
}

// iinaPresent reports whether IINA is on this Mac: in Applications, running, or with settings of its own.
func iinaPresent(home string, hasOwnSettings bool) bool {
	return hasOwnSettings || dirExists("/Applications/IINA.app") || dirExists(filepath.Join(home, "Applications", "IINA.app")) ||
		len(runningExes([]player{iinaPlayer})) > 0
}

// hasSettings reports whether an exported property list holds any setting.
func hasSettings(export []byte) bool {
	v, err := ParsePlist(bytes.NewReader(export))
	m, _ := v.(map[string]any)
	return err == nil && len(m) > 0
}

// planIINA decides what to change: the options to write (nil = leave them) and the connection IINA will offer. A
// connection the user set up already is kept.
func planIINA(s iinaSettings, name string) (options [][]string, using string) {
	for _, o := range s.Options {
		if o[0] == mpvIPCKey && strings.TrimSpace(o[1]) != "" {
			return nil, o[1]
		}
	}
	return append(append([][]string{}, s.Options...), []string{mpvIPCKey, pipe.Path(name)}), name
}

// enableIINA gives IINA the mpv option that opens its connection (IINA Settings > Advanced > Additional mpv options)
// and switches its advanced settings on, which IINA needs to use the option. IINA reads them when a player window
// opens, so it is not closed: the user is told to reopen it.
func enableIINA(home, name string) iinaResult {
	export := proc.Run("defaults", "export", iinaDomain, "-")
	// "defaults export" also succeeds, with an empty list, for an app that was never there
	if !iinaPresent(home, export.OK && hasSettings([]byte(export.Stdout))) {
		return iinaResult{}
	}
	if name == "" {
		return iinaResult{Message: "IINA is skipped: its connection name (Players > Connection details) is empty."}
	}
	s := readIINA([]byte(export.Stdout))
	options, using := planIINA(s, name)
	if options == nil && s.Advanced {
		return iinaResult{Message: "IINA was already set up (" + mpvIPCKey + "=" + using + ").", Using: using, OK: true}
	}
	if options != nil && s.Odd {
		return iinaResult{Message: "IINA: its mpv options could not all be read, so they were left alone. Add " + mpvIPCKey + "=" + pipe.Path(name) + " in IINA Settings > Advanced."}
	}
	if options != nil && !proc.Run("defaults", "write", iinaDomain, "userOptions", oldStylePlist(options)).OK {
		return iinaResult{Message: "IINA: could not change its settings."}
	}
	if !s.Advanced && !proc.Run("defaults", "write", iinaDomain, "enableAdvancedSettings", "-bool", "true").OK {
		return iinaResult{Message: "IINA: could not switch its advanced settings on."}
	}
	msg := "IINA set up (Settings > Advanced); it takes effect the next time IINA starts."
	if len(runningExes([]player{iinaPlayer})) > 0 {
		msg = "IINA set up (Settings > Advanced); quit IINA and open it again to connect."
	}
	return iinaResult{Message: msg, Using: using, Edited: true, OK: true}
}
