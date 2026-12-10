package playersetup

import (
	"reflect"
	"strings"
	"testing"

	"github.com/CptPakundo/MPRP/internal/pipe"
)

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
