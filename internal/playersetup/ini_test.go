package playersetup

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestSetIniValueAgainstJS(t *testing.T) {
	f, err := os.Open("testdata/ini.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := gzip.NewReader(f)
	var cases []struct{ Text, Sec, Key, Value, Out string }
	if err := json.NewDecoder(zr).Decode(&cases); err != nil {
		t.Fatal(err)
	}
	bad := 0
	for i, c := range cases {
		if got := setIniValue(c.Text, c.Sec, c.Key, c.Value); got != c.Out {
			bad++
			if bad < 5 {
				t.Errorf("case %d: %q [%s] %s=%s\n got %q\nwant %q", i, c.Text, c.Sec, c.Key, c.Value, got, c.Out)
			}
		}
	}
	if len(cases) < 500 {
		t.Fatal("too few cases")
	}
}

func TestAddMpvConfLine(t *testing.T) {
	got := addMpvConfLine("\ufeffvo=gpu\r\n[p]\r\nfs=yes\r\n", "input-ipc-server", "mpvsocket")
	if !strings.HasPrefix(got, "\ufeff# ") || !strings.Contains(got, "\r\ninput-ipc-server=mpvsocket\r\nvo=gpu\r\n[p]") {
		t.Errorf("got %q", got)
	}
	if v, ok := mpvConfValue(got, "input-ipc-server"); !ok || v != "mpvsocket" {
		t.Errorf("the added line must be read back, got %q", v)
	}
	got = addMpvConfLine("vo=gpu\n", "input-ipc-server", "mpvsocket")
	if strings.Contains(got, "\r") || !strings.HasSuffix(got, "input-ipc-server=mpvsocket\nvo=gpu\n") {
		t.Errorf("LF file: got %q", got)
	}
}
