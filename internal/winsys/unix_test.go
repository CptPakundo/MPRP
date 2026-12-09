package winsys

import (
	"bufio"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/playersetup"
)

func TestLoginItemPaths(t *testing.T) {
	t.Setenv("MPRP_HOME", "")
	home := filepath.Join("home", "someone")
	if got, want := loginItemPath("darwin", home, ""), filepath.Join(home, "Library", "LaunchAgents", "io.github.cptpakundo.mprp.plist"); got != want {
		t.Errorf("macOS: %s, want %s", got, want)
	}
	if got, want := loginItemPath("linux", home, ""), filepath.Join(home, ".config", "autostart", "mprp.desktop"); got != want {
		t.Errorf("Linux: %s, want %s", got, want)
	}
	if got, want := loginItemPath("linux", home, filepath.Join("cfg")), filepath.Join("cfg", "autostart", "mprp.desktop"); got != want {
		t.Errorf("Linux with XDG_CONFIG_HOME: %s, want %s", got, want)
	}
	if loginItemPath("linux", "", "") != "" || loginItemPath("darwin", "", "x") != "" {
		t.Error("no home folder, no login item")
	}
	// a copy with a data folder of its own gets a login item of its own
	t.Setenv("MPRP_HOME", filepath.Join("tmp", "test-copy"))
	p := loginItemPath("linux", home, "")
	if !strings.Contains(p, "mprp-") || p == filepath.Join(home, ".config", "autostart", "mprp.desktop") {
		t.Errorf("isolated copy: %s", p)
	}
}

func TestLoginItemContent(t *testing.T) {
	t.Setenv("MPRP_HOME", "")
	plist := loginItem("darwin", "/Applications/MPRP.app/Contents/MacOS/MPRP", "")
	for _, want := range []string{"<string>io.github.cptpakundo.mprp</string>",
		"<string>/Applications/MPRP.app/Contents/MacOS/MPRP</string>", "<string>--background</string>", "<key>RunAtLoad</key>\n\t<true/>"} {
		if !strings.Contains(plist, want) {
			t.Errorf("plist lacks %q:\n%s", want, plist)
		}
	}
	if strings.Contains(plist, "MPRP_HOME") {
		t.Error("no data folder of its own, no environment")
	}
	if v, err := playersetup.ParsePlist(strings.NewReader(plist)); err != nil || v.(map[string]any)["RunAtLoad"] != true {
		t.Errorf("the plist must be readable: %v %v", v, err)
	}
	// odd characters are escaped
	plist = loginItem("darwin", "/Apps/A & B <x>/MPRP", "/data/My \"copy\"")
	if !strings.Contains(plist, "A &amp; B &lt;x&gt;") || !strings.Contains(plist, "<key>MPRP_HOME</key>") {
		t.Errorf("escaping:\n%s", plist)
	}
	if v, err := playersetup.ParsePlist(strings.NewReader(plist)); err != nil {
		t.Errorf("escaped plist unreadable: %v", err)
	} else if args := v.(map[string]any)["ProgramArguments"].([]any); args[0] != "/Apps/A & B <x>/MPRP" {
		t.Errorf("program: %v", args)
	}

	desktop := loginItem("linux", "/opt/MPRP/MPRP", "")
	for _, want := range []string{"[Desktop Entry]\n", "Type=Application\n", `Exec="/opt/MPRP/MPRP" --background` + "\n", "Name=MPRP\n"} {
		if !strings.Contains(desktop, want) {
			t.Errorf("desktop entry lacks %q:\n%s", want, desktop)
		}
	}
	desktop = loginItem("linux", "/opt/a b/MPRP", "/data/x")
	if !strings.Contains(desktop, `Exec=env "MPRP_HOME=/data/x" "/opt/a b/MPRP" --background`) {
		t.Errorf("with a data folder:\n%s", desktop)
	}
}

func TestExecQuote(t *testing.T) {
	cases := map[string]string{
		"/usr/bin/app":      `"/usr/bin/app"`,
		"/a b/app":          `"/a b/app"`,
		`/x"y/app`:          `"/x\\"y/app"`,
		"/cost$5/app":       `"/cost\\$5/app"`,
		"/back`tick/app":    "\"/back\\\\`tick/app\"",
		`/back\slash/app`:   `"/back\\\\slash/app"`,
		"/100%/app":         `"/100%%/app"`,
		"/line\nbreak/app":  `"/line break/app"`,
		"/ünïcode/app":      `"/ünïcode/app"`,
		"/semi;colon/app":   `"/semi;colon/app"`,
		"/apostrophe's/app": `"/apostrophe's/app"`,
	}
	for in, want := range cases {
		if got := execQuote(in); got != want {
			t.Errorf("execQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestOsReleaseName(t *testing.T) {
	text := "NAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nPRETTY_NAME=\"Ubuntu 24.04.1 LTS\"\nID=ubuntu\n"
	if got := osReleaseName(bufio.NewScanner(strings.NewReader(text))); got != "Ubuntu 24.04.1 LTS" {
		t.Errorf("got %q", got)
	}
	if got := osReleaseName(bufio.NewScanner(strings.NewReader("PRETTY_NAME=Arch Linux\n"))); got != "Arch Linux" {
		t.Errorf("unquoted: %q", got)
	}
	if got := osReleaseName(bufio.NewScanner(strings.NewReader("ID=x\n"))); got != "" {
		t.Errorf("missing: %q", got)
	}
}

func TestTranslocatedAppGetsNoLoginItem(t *testing.T) {
	if !translocated("/private/var/folders/ab/xyz/T/AppTranslocation/0A1B/d/MPRP.app/Contents/MacOS/MPRP") {
		t.Error("a translocated app must be recognised")
	}
	if translocated("/Applications/MPRP.app/Contents/MacOS/MPRP") {
		t.Error("an app in Applications is not translocated")
	}
}
