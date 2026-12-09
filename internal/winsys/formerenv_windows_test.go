//go:build windows

package winsys

import (
	"os"
	"testing"

	"github.com/CptPakundo/MPRP/internal/core"
)

// onlyFormerHome is the environment a copy of the former version gives the copy it updated itself to, when it has a
// data folder of its own: MPCRPC_HOME and no MPRP_HOME. main adopts it first (core.AdoptFormerEnv).
func onlyFormerHome(t *testing.T, home string) {
	t.Setenv("MPRP_HOME", "")
	os.Unsetenv("MPRP_HOME")
	t.Setenv("MPCRPC_HOME", home)
	core.AdoptFormerEnv()
}

// The single-instance mutexes follow the former variable too: the updated copy waits for the old copy's own mutex,
// never for the installed program's.
func TestInstanceNamesFollowTheFormerHomeVariable(t *testing.T) {
	onlyFormerHome(t, `C:\Temp\Home`)
	got := instanceNames()
	if len(got) != 2 || got[0] != `Local\MPRP-3e950f5e-single-instance` || got[1] != `Local\MPCvibedRPC-3e950f5e-single-instance` {
		t.Errorf("instanceNames() = %q", got)
	}
	onlyFormerHome(t, `D:\Portable\data`)
	if got := instanceNames(); len(got) != 2 || got[0] != `Local\MPRP-91f0a588-single-instance` {
		t.Errorf("instanceNames() for another folder = %q", got)
	}
}
