package playersetup

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/pipe"
)

func TestMatchExes(t *testing.T) {
	mac := "/sbin/launchd\n/Applications/IINA.app/Contents/MacOS/IINA\n/Applications/VLC.app/Contents/MacOS/VLC\n/usr/libexec/xpcproxy\n/opt/homebrew/bin/mpv\n"
	linux := "systemd\nbash\ncelluloid\nvlc\nharuna\nmpvpaper\n"
	all := append(append(append([]player{}, otherPlayers...), unixPlayers...), players...)
	names := func(exes []string) []string {
		var out []string
		for _, p := range all {
			for _, e := range exes {
				if p.belongs(e) {
					out = append(out, p.name)
					break
				}
			}
		}
		return out
	}
	if got := names(matchExes(mac, all)); !reflect.DeepEqual(got, []string{"mpv", "VLC", "IINA"}) {
		t.Errorf("macOS: %v", got)
	}
	if got := names(matchExes(linux, all)); !reflect.DeepEqual(got, []string{"VLC", "Celluloid", "Haruna"}) {
		t.Errorf("Linux: %v", got)
	}
	if got := matchExes(mac, []player{vlcPlayer}); len(got) != 1 {
		t.Errorf("VLC only: %v", got)
	}
}

// What "defaults export com.colliderli.iina -" writes (shortened to the parts that matter, plus a few others).
const iinaExport = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>SUEnableAutomaticChecks</key>
	<false/>
	<key>enableAdvancedSettings</key>
	<%s/>
	<key>recentDocuments</key>
	<array>
		<data>
		Ym9va21hcms=
		</data>
	</array>
	<key>subTextSize</key>
	<real>32.5</real>
	<key>userOptions</key>
	<array>%s</array>
	<key>windowCount</key>
	<integer>3</integer>
</dict>
</plist>
`

func iinaWith(advanced bool, rows ...[2]string) []byte {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString("\n\t\t<array>\n\t\t\t<string>" + r[0] + "</string>\n\t\t\t<string>" + r[1] + "</string>\n\t\t</array>")
	}
	adv := "false"
	if advanced {
		adv = "true"
	}
	return []byte(strings.Replace(strings.Replace(iinaExport, "%s", adv, 1), "%s", b.String(), 1))
}

func TestReadIINA(t *testing.T) {
	s := readIINA(iinaWith(true, [2]string{"hwdec", "auto"}, [2]string{"sub-scale", "1.2"}))
	if !s.Advanced || !reflect.DeepEqual(s.Options, [][]string{{"hwdec", "auto"}, {"sub-scale", "1.2"}}) {
		t.Errorf("got %+v", s)
	}
	if s := readIINA(nil); s.Advanced || s.Options != nil {
		t.Errorf("nothing exported: %+v", s)
	}
	if s := readIINA([]byte("not a plist")); s.Advanced || s.Options != nil {
		t.Errorf("garbage: %+v", s)
	}
	v, err := ParsePlist(strings.NewReader(string(iinaWith(false))))
	if err != nil {
		t.Fatal(err)
	}
	m := v.(map[string]any)
	if m["windowCount"] != int64(3) || m["subTextSize"] != 32.5 || m["SUEnableAutomaticChecks"] != false || len(m["recentDocuments"].([]any)) != 1 {
		t.Errorf("other values: %v", m)
	}
}

func TestPlanIINA(t *testing.T) {
	path := pipe.Path("iina-mpvsocket")
	// nothing set up: the option is added after the user's own
	opts, using := planIINA(iinaSettings{Options: [][]string{{"hwdec", "auto"}}}, "iina-mpvsocket")
	if using != "iina-mpvsocket" || !reflect.DeepEqual(opts, [][]string{{"hwdec", "auto"}, {"input-ipc-server", path}}) {
		t.Errorf("fresh: %v %q", opts, using)
	}
	// a connection the user set up is kept and adopted
	opts, using = planIINA(iinaSettings{Advanced: true, Options: [][]string{{"input-ipc-server", "/tmp/my-iina"}}}, "iina-mpvsocket")
	if opts != nil || using != "/tmp/my-iina" {
		t.Errorf("kept: %v %q", opts, using)
	}
	// an empty value does not count
	opts, _ = planIINA(iinaSettings{Options: [][]string{{"input-ipc-server", " "}}}, "x")
	if len(opts) != 2 {
		t.Errorf("empty value: %v", opts)
	}
}

func TestOldStylePlist(t *testing.T) {
	got := oldStylePlist([][]string{{"hwdec", "auto"}, {"input-ipc-server", `/tmp/a "b"\c`}})
	want := `(("hwdec", "auto"), ("input-ipc-server", "/tmp/a \"b\"\\c"))`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if oldStylePlist(nil) != "()" {
		t.Error("an empty list")
	}
}

func TestMpvConfPathsUnix(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	paths, _ := mpvConfPathsUnix("/home/someone")
	if !reflect.DeepEqual(paths, []string{filepath.Join(cfg, "mpv", "mpv.conf")}) {
		t.Errorf("XDG: %v", paths)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	paths, _ = mpvConfPathsUnix("/home/someone")
	if !reflect.DeepEqual(paths, []string{filepath.Join("/home/someone", ".config", "mpv", "mpv.conf")}) {
		t.Errorf("home: %v", paths)
	}
}

// "defaults export" of a domain that does not exist gives an empty list: that is not an IINA.
func TestHasSettings(t *testing.T) {
	empty := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict/>
</plist>
`
	if hasSettings([]byte(empty)) || hasSettings(nil) || hasSettings([]byte("garbage")) {
		t.Error("an empty or broken export holds no settings")
	}
	if !hasSettings(iinaWith(false)) {
		t.Error("IINA's export holds settings")
	}
}
