package core

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDefaultPauseClearIsThirtyMinutes(t *testing.T) {
	if got := DefaultConfig().PauseClearMinutes; got != 30 {
		t.Errorf("PauseClearMinutes default = %d, want 30", got)
	}
}

// The env lines of tools/ci/former-names.txt (which the release check reads) are FormerEnv, in the same order.
func TestFormerEnvMatchesTheList(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "tools", "ci", "former-names.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var listed [][2]string
	for _, line := range strings.Split(string(b), "\n") {
		if w := strings.Fields(line); len(w) == 3 && w[0] == "env" {
			listed = append(listed, [2]string{w[1], w[2]})
		}
	}
	if !reflect.DeepEqual(listed, FormerEnv) {
		t.Errorf("former-names.txt lists %v, FormerEnv is %v", listed, FormerEnv)
	}
}
