package playersetup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestPlayersIniCandidates(t *testing.T) {
	pf, ad := t.TempDir(), t.TempDir()
	t.Setenv("ProgramFiles", pf)
	t.Setenv("ProgramFiles(x86)", "")
	t.Setenv("APPDATA", ad)
	touch := func(parts ...string) string {
		f := filepath.Join(parts...)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("[x]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}
	hc := touch(pf, "MPC-HC", "mpc-hc64.ini")
	be1 := touch(pf, "MPC-BE x64", "mpc-be64.ini")
	be2 := touch(ad, "MPC-BE", "mpc-be.ini")
	touch(ad, "MPC-HC", "mpc-hc.ini") // MPC-HC does not keep a user ini there

	if got := players[0].iniCandidates(nil); len(got) != 1 || got[0] != hc {
		t.Errorf("MPC-HC: %v", got)
	}
	got := players[1].iniCandidates(nil)
	if len(got) != 2 || got[0] != be1 || got[1] != be2 {
		t.Errorf("MPC-BE: %v", got)
	}
	if !players[1].installed(nil, got) {
		t.Error("MPC-BE with settings should count as installed")
	}
}

func TestPlayerBelongs(t *testing.T) {
	for exe, want := range map[string][2]bool{
		`C:\Program Files\MPC-HC\mpc-hc64.exe`:     {true, false},
		`C:\Program Files\MPC-BE x64\mpc-be64.exe`: {false, true},
		`C:\Program Files\MPC-BE\MPC-BE.EXE`:       {false, true},
		`C:\Program Files\Other\mpc-be-helper.exe`: {false, false},
	} {
		if got := [2]bool{players[0].belongs(exe), players[1].belongs(exe)}; got != want {
			t.Errorf("%s: %v, want %v", exe, got, want)
		}
	}
}

// MPC-BE keeps its switch in [WebServer] (keys EnableWebServer and Port), unlike MPC-HC's [Settings].
func TestMpcBeIniEdit(t *testing.T) {
	p := players[1]
	in := "[Settings]\nLanguage=en\n[WebServer]\nEnableWebServer=0\nPort=13579\nLocalhostOnly=1\n"
	out := setIniValue(setIniValue(in, p.section, p.enableKey, "1"), p.section, p.portKey, "13580")
	want := "[Settings]\nLanguage=en\n[WebServer]\nEnableWebServer=1\nPort=13580\nLocalhostOnly=1\n"
	if out != want {
		t.Errorf("got %q", out)
	}
}
func TestParseRegDword(t *testing.T) {
	out := "\r\nHKEY_CURRENT_USER\\Software\\MPC-HC\\MPC-HC\\Settings\r\n    EnableWebServer    REG_DWORD    0x1\r\n\r\n"
	if n := parseRegDword(out); n != 1 {
		t.Errorf("got %d", n)
	}
	if n := parseRegDword("    WebServerPort    REG_DWORD    0x350b\r\n"); n != 13579 {
		t.Errorf("port: got %d", n)
	}
	if n := parseRegDword("ERROR: The system was unable to find the specified registry key or value."); n != -1 {
		t.Errorf("missing: got %d", n)
	}
}

// Every sentence of the setup's answer, whole: describeSetup words what was done and whether all of it worked.
func TestDescribeSetup(t *testing.T) {
	hc := mpcSetup{ok: true, done: []string{"MPC-HC"}}
	mpvOK := mpvResult{Message: "mpv set up (mpv.conf); it takes effect the next time mpv starts.", Using: "sample", Edited: "mpv.conf", OK: true}
	vlcOK := vlcResult{Message: "VLC web interface switched on (port 8080, for this PC only).", Port: 8080, OK: true}
	for _, c := range []struct {
		name     string
		mpc      mpcSetup
		reopened bool
		mpv      mpvResult
		vlc      vlcResult
		qt       bool
		want     string
		wantOK   bool
	}{
		{"nothing found", mpcSetup{ok: true}, false, mpvResult{}, vlcResult{}, false,
			"MPC-HC web interface switched on (port 13579).", true},
		{"nothing found, the registry write failed", mpcSetup{}, false, mpvResult{}, vlcResult{}, false,
			"MPC-HC web interface switched on (port 13579).", false},
		{"both MPC players, this PC only, reopened", mpcSetup{ok: true, done: []string{"MPC-HC", "MPC-BE"}, locked: true}, true, mpvResult{}, vlcResult{}, false,
			"MPC-HC and MPC-BE web interface switched on (port 13579, for this PC only). The player was reopened.", true},
		{"MPC-HC left as the user had it", hc, false, mpvResult{}, vlcResult{}, false,
			"MPC-HC web interface switched on (port 13579).", true},
		{"an MPC player that could not be set", mpcSetup{done: []string{"MPC-BE"}}, false, mpvResult{}, vlcResult{}, false,
			"MPC-BE web interface switched on (port 13579).", false},
		{"an mpv failure", hc, false, mpvResult{Message: "mpv: could not write mpv.conf."}, vlcResult{}, false,
			"MPC-HC web interface switched on (port 13579). mpv: could not write mpv.conf.", false},
		{"MPC-QT only", mpcSetup{ok: true}, false, mpvResult{}, vlcResult{}, true,
			"MPC-QT needs no setup.", true},
		{"mpv only", mpcSetup{ok: true}, false, mpvOK, vlcResult{}, false,
			"mpv set up (mpv.conf); it takes effect the next time mpv starts.", true},
		{"a VLC failure", hc, false, mpvResult{}, vlcResult{Message: "VLC: could not write vlcrc."}, false,
			"MPC-HC web interface switched on (port 13579). VLC: could not write vlcrc.", false},
		{"everything", mpcSetup{ok: true, done: []string{"MPC-HC"}, locked: true}, true, mpvOK, vlcOK, true,
			"MPC-HC web interface switched on (port 13579, for this PC only). The player was reopened. MPC-QT needs no setup. " +
				"mpv set up (mpv.conf); it takes effect the next time mpv starts. VLC web interface switched on (port 8080, for this PC only).", true},
	} {
		got, ok := describeSetup(13579, c.mpc, c.reopened, c.mpv, c.vlc, c.qt)
		if got != c.want || ok != c.wantOK {
			t.Errorf("%s:\n got  %q, ok %v\n want %q, ok %v", c.name, got, ok, c.want, c.wantOK)
		}
	}
}

// What the caller is told when the players have to be closed first.
func TestOpenPlayersMessage(t *testing.T) {
	for _, c := range []struct {
		mpc, vlc bool
		want     string
	}{
		{true, false, "MPC-HC or MPC-BE is open and has to be closed for a moment (it will reopen)."},
		{false, true, "VLC is open and has to be closed for a moment (it will reopen)."},
		{true, true, "MPC-HC or MPC-BE and VLC are open and have to be closed for a moment (they will reopen)."},
	} {
		if got := openPlayersMessage(c.mpc, c.vlc); got != c.want {
			t.Errorf("openPlayersMessage(%v, %v) = %q, want %q", c.mpc, c.vlc, got, c.want)
		}
	}
}

// A VLC that is not running: its vlcrc is edited, nothing is started, and the answer says when it takes effect. The
// vlcrc is in a temp folder and no program is named, so nothing outside it is touched.
func TestSetUpVlcLeftAlone(t *testing.T) {
	file := filepath.Join(t.TempDir(), "vlc", "vlcrc")
	noReopen := func(exes []string) { t.Errorf("a VLC that was left alone was reopened: %v", exes) }
	r := setUpVlc(vlcSpot{file: file}, 8081, "sample-pass", noReopen)
	want := "VLC web interface switched on (port 8081, for this PC only). It takes effect the next time VLC starts."
	if r.Message != want || r.Edited != file || !r.OK || r.Port != 8081 || r.Password != "sample-pass" {
		t.Fatalf("a vlcrc without the web interface: %+v", r)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := vlcrcValue(string(b), "extraintf"); v != "http" {
		t.Errorf("extraintf = %q in %q", v, b)
	}
	if v, _ := vlcrcValue(string(b), "http-host"); v != "127.0.0.1" {
		t.Errorf("http-host = %q in %q", v, b)
	}

	// already on: no sentence about a restart, the file is not Edited
	spot := vlcSpot{file: file}
	spot.read()
	r = setUpVlc(spot, 8081, "other", noReopen)
	if r.Message != "VLC's web interface was already on (port 8081)." || r.Edited != "" || !r.OK || r.Password != "sample-pass" {
		t.Errorf("a vlcrc with the web interface on: %+v", r)
	}
}

// A VLC that was closed for the setup: reopen is handed its programs once, and the answer says it was reopened; it is
// reopened even when its vlcrc could not be written. reopen only records, so no program is started.
func TestSetUpVlcReopens(t *testing.T) {
	exes := []string{"sample/vlc", "sample/vlc"}
	var got [][]string
	record := func(e []string) { got = append(got, e) }

	file := filepath.Join(t.TempDir(), "vlc", "vlcrc")
	r := setUpVlc(vlcSpot{file: file, exes: exes}, 8081, "sample-pass", record)
	want := "VLC web interface switched on (port 8081, for this PC only). VLC was reopened."
	if r.Message != want || r.Edited != file || !r.OK {
		t.Errorf("a VLC that was closed: %+v", r)
	}
	if !reflect.DeepEqual(got, [][]string{exes}) {
		t.Errorf("reopen calls: %v, want one with %v", got, exes)
	}

	got = nil
	blocker := filepath.Join(t.TempDir(), "not-a-folder")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r = setUpVlc(vlcSpot{file: filepath.Join(blocker, "vlcrc"), exes: exes}, 8081, "sample-pass", record)
	if r.OK || r.Edited != "" || !strings.HasPrefix(r.Message, "VLC: could not create ") {
		t.Errorf("a vlcrc that cannot be written: %+v", r)
	}
	if !reflect.DeepEqual(got, [][]string{exes}) {
		t.Errorf("a VLC that was closed must be reopened when the write fails: reopen calls %v", got)
	}

	got = nil
	if r = setUpVlc(vlcSpot{exes: exes}, 8081, "sample-pass", record); r != (vlcResult{}) || got != nil {
		t.Errorf("no vlcrc: %+v, reopen calls %v", r, got)
	}
}

// Whether VLC is closed for the setup: only when its vlcrc has to change and it is running. A VLC that is not closed
// loses its programs, so it is not reopened either.
func TestVlcDecideClose(t *testing.T) {
	ready := "extraintf=http\nhttp-password=sample\n"
	running := []string{"sample/vlc"}
	for _, c := range []struct {
		name string
		v    vlcSpot
		want bool
	}{
		{"running, vlcrc to change", vlcSpot{file: "vlcrc", exes: running}, true},
		{"no vlcrc", vlcSpot{exes: running}, false},
		{"vlcrc ready", vlcSpot{file: "vlcrc", text: ready, exes: running}, false},
		{"not running", vlcSpot{file: "vlcrc"}, false},
	} {
		if got := c.v.mustClose(); got != c.want {
			t.Errorf("%s: mustClose = %v", c.name, got)
		}
		v := c.v
		if got := v.decideClose(); got != c.want || (len(v.exes) > 0) != c.want {
			t.Errorf("%s: decideClose = %v, programs kept %v", c.name, got, v.exes)
		}
	}
}

// The answer on macOS while VLC has to be closed first names VLC alone.
func TestVlcNeedsCloseMac(t *testing.T) {
	want := Result{NeedsClose: true, Message: "VLC is open and has to be closed for a moment (it will reopen)."}
	if got := vlcNeedsCloseMac(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// What the window receives: the exact bytes, without the password, and the empty answer without the optional parts.
func TestSetupResultJSON(t *testing.T) {
	full := Result{OK: true, NeedsClose: true, Message: "Sample.", Edited: []string{"a.conf", "b.conf"}, MpvPipe: "samplepipe",
		VlcPort: 8081, VlcPassword: "never-sent", IinaPipe: "iinapipe", SettingsChanged: true}
	for _, c := range []struct {
		name string
		r    Result
		want string
	}{
		{"full", full, `{"ok":true,"needsClose":true,"message":"Sample.","edited":["a.conf","b.conf"],"mpvPipe":"samplepipe","vlcPort":8081,"iinaPipe":"iinapipe","settingsChanged":true}`},
		{"empty", Result{}, `{"ok":false,"message":""}`},
	} {
		b, err := json.Marshal(c.r)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != c.want {
			t.Errorf("%s:\n got  %s\n want %s", c.name, b, c.want)
		}
	}
}

func TestSetupRunsOnceAtATime(t *testing.T) {
	setupLock.Lock()
	defer setupLock.Unlock()
	r := SetUp(Request{Port: 13579, MayClose: true})
	if r.OK || !strings.Contains(r.Message, "already running") {
		t.Errorf("a second setup gave %+v, want the already-running answer", r)
	}
}

func TestWaitUntilGone(t *testing.T) {
	if !waitUntilGone(func() bool { return false }, time.Millisecond, time.Second) {
		t.Error("players that are gone must end the wait at once")
	}
	calls := 0
	if !waitUntilGone(func() bool { calls++; return calls < 4 }, time.Millisecond, 5*time.Second) || calls != 4 {
		t.Errorf("a player that leaves after 3 checks: calls = %d", calls)
	}
	start := time.Now()
	if waitUntilGone(func() bool { return true }, 5*time.Millisecond, 40*time.Millisecond) {
		t.Error("a player that stays must make the wait give up")
	}
	if d := time.Since(start); d < 40*time.Millisecond || d > 2*time.Second {
		t.Errorf("gave up after %v, want about 40ms", d)
	}
}

// The programs setup and diagnostics look for, per system, as they were before the player table: a lost process name
// would leave MPC-HC open while its settings change, or a running player out of the diagnostics. Only the accessors
// may change here, never the lists.
func TestProcessNamesPerSystem(t *testing.T) {
	describe := func(list []player) []string {
		var out []string
		for _, p := range list {
			out = append(out, p.name()+": "+strings.Join(p.procs(), " "))
		}
		return out
	}
	windows := []string{
		"MPC-HC: mpc-hc mpc-hc64", "MPC-BE: mpc-be mpc-be64", "MPC-QT: mpc-qt", "mpv: mpv", "VLC: vlc",
		"PotPlayer: potplayermini64 potplayermini potplayer64 potplayer",
	}
	unix := append(append([]string{}, windows...),
		"IINA: iina", "Celluloid: celluloid", "Haruna: haruna", "SMPlayer: smplayer", "GNOME Videos: totem",
		"Showtime: showtime", "Clapper: clapper", "Dragon Player: dragonplayer", "Kodi: kodi kodi.bin", "Parole: parole",
		"Xplayer: xplayer", "QMPlay2: qmplay2")
	for goos, want := range map[string][]string{"windows": windows, "darwin": unix, "linux": unix, "freebsd": unix} {
		if got := describe(lookedFor(goos)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s looks for\n%q\nwant\n%q", goos, got, want)
		}
	}
	for _, c := range []struct {
		what string
		got  []player
		want []string
	}{
		{"closed while MPC's settings change", players, []string{"MPC-HC: mpc-hc mpc-hc64", "MPC-BE: mpc-be mpc-be64"}},
		{"looked at by setup", otherPlayers, []string{"MPC-QT: mpc-qt", "mpv: mpv", "VLC: vlc"}},
		{"one by one", []player{mpcQTPlayer, mpvPlayer, vlcPlayer, iinaPlayer}, []string{"MPC-QT: mpc-qt", "mpv: mpv", "VLC: vlc", "IINA: iina"}},
	} {
		if got := describe(c.got); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
	}
}
