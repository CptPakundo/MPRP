package playersetup

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/CptPakundo/MPRP/internal/proc"
)

// player describes where one supported player keeps its web-interface switch.
type player struct {
	name        string
	procs       []string // process names without .exe
	regKey      string   // registry key that holds the two values
	section     string   // the same two values inside the player's .ini file
	enableKey   string
	portKey     string
	localKey    string // "answer this PC only"
	iniNames    []string
	installDirs []string // under Program Files
	userIniDir  string   // under %APPDATA%, where a player may keep its .ini
	always      bool     // switch the registry values on even when no install is found
}

// regKeyDepth is how many backslash-separated parts of a player's registry key make up its vendor key (HKCU, Software, Vendor).
const regKeyDepth = 3

var players = []player{
	{
		name: "MPC-HC", procs: []string{"mpc-hc", "mpc-hc64"},
		regKey: `HKCU\Software\MPC-HC\MPC-HC\Settings`, section: "Settings", enableKey: "EnableWebServer", portKey: "WebServerPort", localKey: "WebServerLocalhostOnly",
		iniNames:    []string{"mpc-hc.ini", "mpc-hc64.ini"},
		installDirs: []string{"MPC-HC", `K-Lite Codec Pack\MPC-HC64`, `K-Lite Codec Pack\MPC-HC`},
		always:      true,
	},
	{
		name: "MPC-BE", procs: []string{"mpc-be", "mpc-be64"},
		regKey: `HKCU\Software\MPC-BE\WebServer`, section: "WebServer", enableKey: "EnableWebServer", portKey: "Port", localKey: "LocalhostOnly",
		iniNames:    []string{"mpc-be.ini", "mpc-be64.ini"},
		installDirs: []string{"MPC-BE", "MPC-BE x64"},
		userIniDir:  "MPC-BE",
	},
}

func (p player) iniCandidates(extraDirs []string) []string {
	var dirs []string
	dirs = append(dirs, extraDirs...)
	for _, pf := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		if pf != "" {
			for _, d := range p.installDirs {
				dirs = append(dirs, filepath.Join(pf, d))
			}
		}
	}
	if ad := os.Getenv("APPDATA"); ad != "" && p.userIniDir != "" {
		dirs = append(dirs, filepath.Join(ad, p.userIniDir))
	}
	seen := map[string]bool{}
	var out []string
	for _, d := range dirs {
		if seen[d] {
			continue
		}
		seen[d] = true
		for _, n := range p.iniNames {
			f := filepath.Join(d, n)
			if _, err := os.Stat(f); err == nil {
				out = append(out, f)
			}
		}
	}
	return out
}

// installed reports whether the player seems to be on this PC (it is running, has an install folder or settings).
func (p player) installed(running []string, inis []string) bool {
	if len(running) > 0 || len(inis) > 0 {
		return true
	}
	for _, pf := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		for _, d := range p.installDirs {
			if pf != "" {
				if _, err := os.Stat(filepath.Join(pf, d)); err == nil {
					return true
				}
			}
		}
	}
	if parts := strings.Split(p.regKey, `\`); len(parts) >= regKeyDepth {
		return proc.Run("reg", "query", strings.Join(parts[:regKeyDepth], `\`)).OK
	}
	return false
}

// belongs reports whether an executable path is one of the player's programs.
func (p player) belongs(exe string) bool {
	base := strings.ToLower(exe[strings.LastIndexAny(exe, `\/`)+1:])
	base = strings.TrimSuffix(base, ".exe")
	for _, n := range p.procs {
		if base == n {
			return true
		}
	}
	return false
}

// otherPlayers are only looked for (diagnostics, the setup of mpv and VLC): they have no web interface switch of MPC's
// kind. Only VLC is ever closed, and only when its settings have to change.
var otherPlayers = []player{mpcQTPlayer, mpvPlayer, vlcPlayer}

// readOnlyPlayers need no setup and are only named in diagnostics.
var readOnlyPlayers = []player{{name: "PotPlayer", procs: []string{"potplayermini64", "potplayermini", "potplayer64", "potplayer"}}}

var (
	mpcQTPlayer = player{name: "MPC-QT", procs: []string{"mpc-qt"}, installDirs: []string{"MPC-QT"}, userIniDir: "mpc-qt"}
	mpvPlayer   = player{name: "mpv", procs: []string{"mpv"}}
	vlcPlayer   = player{name: "VLC", procs: []string{"vlc"}, installDirs: []string{"VideoLAN\\VLC"}, userIniDir: "vlc"}
)

var iinaPlayer = player{name: "IINA", procs: []string{"iina"}}

// unixPlayers are the players looked for on macOS and Linux, besides mpv, VLC and MPC-QT (diagnostics only).
var unixPlayers = []player{
	iinaPlayer,
	{name: "Celluloid", procs: []string{"celluloid"}},
	{name: "Haruna", procs: []string{"haruna"}},
	{name: "SMPlayer", procs: []string{"smplayer"}},
	{name: "GNOME Videos", procs: []string{"totem"}},
	{name: "Showtime", procs: []string{"showtime"}},
	{name: "Clapper", procs: []string{"clapper"}},
	{name: "Dragon Player", procs: []string{"dragonplayer"}},
	{name: "Kodi", procs: []string{"kodi", "kodi.bin"}},
	{name: "Parole", procs: []string{"parole"}},
	{name: "Xplayer", procs: []string{"xplayer"}},
	{name: "QMPlay2", procs: []string{"qmplay2"}},
}

// runningExes lists the paths of the running programs of the given players.
func runningExes(list []player) []string {
	if !isWindows {
		return unixRunningExes(list)
	}
	var names []string
	for _, p := range list {
		for _, n := range p.procs {
			names = append(names, "'"+n+"'")
		}
	}
	r := proc.Run("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"Get-Process -Name "+strings.Join(names, ",")+" -ErrorAction SilentlyContinue | ForEach-Object { try { $_.Path } catch {} }")
	var out []string
	for _, l := range strings.Split(r.Stdout, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// runningPlayers lists MPC-HC and MPC-BE executables that are running (the ones closed while settings change).
func runningPlayers() []string { return runningExes(players) }

// RunningNames lists the supported players that are running right now ("MPC-HC", "MPC-QT", ...), for diagnostics.
func RunningNames() []string {
	all := lookedFor(runtime.GOOS)
	exes := runningExes(all)
	var out []string
	for _, p := range all {
		for _, e := range exes {
			if p.belongs(e) {
				out = append(out, p.name)
				break
			}
		}
	}
	return out
}

// lookedFor are the players diagnostics looks for on the system goos, in the order RunningNames names them.
func lookedFor(goos string) []player {
	all := append(append(append([]player{}, players...), otherPlayers...), readOnlyPlayers...)
	if goos != "windows" {
		all = append(all, unixPlayers...)
	}
	return all
}

// unixRunningExes lists the running programs of the given players, as ps names them (a full path on macOS, the
// program's name on Linux).
func unixRunningExes(list []player) []string {
	r := proc.Run("ps", "-axo", "comm=")
	return matchExes(r.Stdout, list)
}

// matchExes picks the lines of a process list that belong to one of the players.
func matchExes(psOut string, list []player) []string {
	var out []string
	for _, l := range strings.Split(psOut, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		for _, p := range list {
			if p.belongs(l) {
				out = append(out, l)
				break
			}
		}
	}
	return out
}

// regDword reads a REG_DWORD value (-1 when it is not there).
func regDword(key, name string) int {
	r := proc.Run("reg", "query", key, "/v", name)
	if !r.OK {
		return -1
	}
	return parseRegDword(r.Stdout)
}

// parseRegDword finds the number in reg.exe's answer ("    EnableWebServer    REG_DWORD    0x1").
func parseRegDword(out string) int {
	f := strings.Fields(out)
	for i := 0; i+1 < len(f); i++ {
		if f[i] == "REG_DWORD" {
			if n, err := strconv.ParseInt(strings.TrimPrefix(f[i+1], "0x"), 16, 64); err == nil {
				return int(n)
			}
		}
	}
	return -1
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
