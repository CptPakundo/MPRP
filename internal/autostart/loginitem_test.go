package autostart

import (
	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/playersetup"
)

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
