package winsys

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readState(t *testing.T, dir string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "Local State"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("Local State is not valid JSON: %v\n%s", err, raw)
	}
	return m
}

func boolAt(m map[string]any, key string) (bool, bool) {
	sub, _ := m[key].(map[string]any)
	v, ok := sub["enabled"].(bool)
	return v, ok
}

func TestPrepareProfileKeepsOtherSettings(t *testing.T) {
	dir := t.TempDir()
	existing := `{"startup_boost":{"enabled":true,"last_browser_open_time":"13435995412192726"},"other":{"big":12345678901234567890,"name":"x"},"keep":true}`
	if err := os.WriteFile(filepath.Join(dir, "Local State"), []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	prepareProfile(dir)
	raw, _ := os.ReadFile(filepath.Join(dir, "Local State"))
	m := readState(t, dir)
	if v, _ := boolAt(m, "startup_boost"); v {
		t.Error("startup_boost was not switched off")
	}
	if sb, _ := m["startup_boost"].(map[string]any); sb["last_browser_open_time"] != "13435995412192726" {
		t.Errorf("a sibling setting was lost: %v", sb)
	}
	if m["keep"] != true {
		t.Error("an unrelated setting was lost")
	}
	if !strings.Contains(string(raw), "12345678901234567890") {
		t.Errorf("a large number was changed: %s", raw)
	}
}
