package playersetup

import (
	"os"
	"path/filepath"
	"testing"
)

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
