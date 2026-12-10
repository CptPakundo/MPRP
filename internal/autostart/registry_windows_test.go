//go:build windows

package autostart

import (
	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/proc"
)

// The registry read gives what `reg query` gave. Read-only: it only looks at values, and never writes.
func TestRegistryRunValueMatchesRegExe(t *testing.T) {
	if _, ok := registryRunValue("MPRP-test-no-such-value"); ok {
		t.Error("a value that does not exist was found")
	}
	for _, name := range []string{"MPRP", "MPRP-test-no-such-value"} {
		r := proc.Run("reg", "query", runKey, "/v", name)
		data, ok := registryRunValue(name)
		if ok != r.OK {
			t.Errorf("%s: registry read found=%v, reg query found=%v", name, ok, r.OK)
			continue
		}
		// the same data appears in reg's output (after the type), whatever the program is
		if ok && !strings.Contains(r.Stdout, data) {
			t.Errorf("%s: reg query output does not contain the value read from the registry", name)
		}
	}
}
