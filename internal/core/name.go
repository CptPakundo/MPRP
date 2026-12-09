package core

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
)

// Name is the program's name: its data folder, run-at-login entry, window identity and the answer of its local API
// ("app" in /api/ping) carry it.
const Name = "MPRP"

// FormerName is the name the program had before it was renamed. Only the steps that carry an existing install over
// use it: the data folder, the run-at-login entry, the program file's name and the check for a copy of the former
// version that still runs.
const FormerName = "MPCvibedRPC"

// CopyName is the name base (Name or FormerName) for the copy with the data folder home ("": the default one). A copy
// with a data folder of its own (MPRP_HOME) gets a name of its own, derived from that folder, for its run-at-login
// entry, its single-instance lock and its window's taskbar ID, so it never touches the installed copy's.
func CopyName(base, home string) string {
	home = strings.ToLower(strings.TrimRight(strings.TrimSpace(home), `\/`))
	if home == "" {
		return base
	}
	sum := sha256.Sum256([]byte(home))
	return base + "-" + hex.EncodeToString(sum[:4])
}

// FormerEnv pairs each environment variable the program reads with the one the former version read for the same
// thing ({current, former}). The former version starts the copy it updated itself to with its own environment: a copy
// with a data folder of its own passes it as MPCRPC_HOME, and the new copy must use that folder too. The env lines of
// tools/ci/former-names.txt list the same pairs (TestFormerEnvMatchesTheList).
var FormerEnv = [][2]string{
	{"MPRP_HOME", "MPCRPC_HOME"},
	{"MPRP_BROWSER", "MPCRPC_BROWSER"},
	{"MPRP_FOREGROUND", "MPCRPC_FOREGROUND"},
	{"MPRP_UPDATE_API", "MPCRPC_UPDATE_API"},
}

// AdoptFormerEnv gives each variable of FormerEnv that is not set the value of its former twin, when that one is set.
// main calls it first, before anything reads the environment.
func AdoptFormerEnv() {
	for _, p := range FormerEnv {
		if _, set := os.LookupEnv(p[0]); set {
			continue
		}
		if v, set := os.LookupEnv(p[1]); set {
			_ = os.Setenv(p[0], v)
		}
	}
}
