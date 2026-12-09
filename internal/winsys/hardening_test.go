package winsys

import (
	"testing"
)

func TestWebAddress(t *testing.T) {
	for u, want := range map[string]bool{
		"https://example.com/login?a=1":  true,
		"http://127.0.0.1:8080/?t=x":     true,
		"HTTPS://example.com":            true,
		"":                               false,
		"example.com":                    false,
		"file:///C:/Windows/notepad.exe": false,
		`C:\Windows\notepad.exe`:         false,
		"javascript:alert(1)":            false,
		"mailto:someone@example.com":     false,
		"http://":                        false,
		"https:///path":                  false,
		"ms-settings:":                   false,
	} {
		if got := webAddress(u); got != want {
			t.Errorf("webAddress(%q) = %v, want %v", u, got, want)
		}
	}
}

// One copy at a time, per data folder. MPRP_HOME is a temp folder, so the mutex (Windows) or lock file (elsewhere) is
// this test's own and an installed copy is never in the way.
func TestAcquireSingleInstance(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MPRP_HOME", dir)
	t.Cleanup(ReleaseSingleInstance)
	if !AcquireSingleInstance(dir) {
		t.Fatal("the first copy was kept out")
	}
	if !AcquireSingleInstance(dir) {
		t.Fatal("the copy that holds the lock asking again was kept out")
	}
	back := asSecondCopy()
	if AcquireSingleInstance(dir) {
		t.Error("a second copy got in while the first holds the lock")
	}
	back()
	ReleaseSingleInstance()
	if !AcquireSingleInstance(dir) {
		t.Error("the lock was not free after ReleaseSingleInstance")
	}
}
