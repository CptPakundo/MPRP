//go:build linux

package playersetup

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CptPakundo/MPRP/internal/pipe"
)

// The player setup on Linux, from the public entry point to the answer. The file name keeps it off Windows (the
// MPC-HC registry) and macOS (IINA's settings, written through `defaults`). HOME and XDG_CONFIG_HOME are temp
// folders and PATH is empty, so no program is found or started.
func TestSetUpPlayersLinux(t *testing.T) {
	home, cfg := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("MPRP_HOME", t.TempDir())
	t.Setenv("PATH", "")
	const mpris = "VLC, Celluloid, Haruna, SMPlayer and the other video players that offer MPRIS need no setup."

	if !onPath("mpv") { // a runner with mpv installed counts as having mpv
		r := SetUp(Request{Port: 13579, MayClose: true, MpvPipe: "samplepipe", VlcPort: 8081})
		if !r.OK || r.Message != mpris || len(r.Edited) != 0 || r.MpvPipe != "" || r.NeedsClose {
			t.Errorf("without mpv: %+v", r)
		}
		if _, err := os.Stat(filepath.Join(cfg, "mpv")); err == nil {
			t.Error("no folder may be created for an mpv that is not there")
		}
	}

	conf := filepath.Join(cfg, "mpv", "mpv.conf")
	if err := os.MkdirAll(filepath.Dir(conf), 0o755); err != nil {
		t.Fatal(err)
	}
	r := SetUp(Request{Port: 13579, MayClose: true, MpvPipe: "samplepipe", VlcPort: 8081})
	want := Result{OK: true, Edited: []string{conf}, MpvPipe: "samplepipe",
		Message: "mpv set up (mpv.conf); it takes effect the next time mpv starts. " + mpris}
	if !reflect.DeepEqual(r, want) {
		t.Errorf("with an mpv folder:\n got  %+v\n want %+v", r, want)
	}
	b, _ := os.ReadFile(conf)
	if v, _ := mpvConfValue(string(b), "input-ipc-server"); v != pipe.Path("samplepipe") {
		t.Errorf("mpv.conf: %q", b)
	}
}
