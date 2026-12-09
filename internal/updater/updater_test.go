package updater

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func init() { Asset, Magic = "MPRP.exe", "MZ" } // the Windows release, whatever system runs the tests

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2.0.1", "3.0.0", -1}, {"3.0.0", "3.0.0", 0}, {"v3.0.1", "3.0.0", 1}, {"3.0.0-beta", "3.0.0", -1},
		{"3.0.0", "3.0.0-rc1", 1}, {"3.0.0-a", "3.0.0-b", -1}, {"1.10.0", "1.9.0", 1}, {"x", "1.0.0", 0}, {"2.0.1", "2.0.10", -1},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func fakeExe(n int) []byte {
	b := bytes.Repeat([]byte{7}, n)
	b[0], b[1] = 'M', 'Z'
	return b
}

func setup(t *testing.T, exe []byte, sha string, notes string) (*httptest.Server, func()) {
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "MPRP" {
			t.Error("missing UA")
		}
		shaAsset := ""
		if sha != "" {
			shaAsset = fmt.Sprintf(`,{"name":"MPRP.exe.sha256","browser_download_url":"%s/sha"}`, srv.URL)
		}
		fmt.Fprintf(w, `{"tag_name":"v3.1.0","body":%q,"html_url":"https://example/rel","assets":[{"name":"other.zip","browser_download_url":"x"},{"name":"MPRP.exe","browser_download_url":"%s/exe"}%s]}`, notes, srv.URL, shaAsset)
	})
	mux.HandleFunc("/exe", func(w http.ResponseWriter, r *http.Request) { w.Write(exe) })
	mux.HandleFunc("/sha", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, sha+"  MPRP.exe\n") })
	srv = httptest.NewServer(mux)
	old := APIBase
	APIBase = srv.URL
	return srv, func() { APIBase = old; srv.Close() }
}

func TestCheckAndDownload(t *testing.T) {
	exe := fakeExe(2 << 20)
	sum := sha256.Sum256(exe)
	_, done := setup(t, exe, hex.EncodeToString(sum[:]), strings.Repeat("é", 2000))
	defer done()

	info, err := Check(nil, "o/r", "2.0.1")
	if err != nil || !info.Newer || info.Latest != "3.1.0" || info.URL == "" || info.ShaURL == "" || info.Page != "https://example/rel" {
		t.Fatalf("%+v %v", info, err)
	}
	if n := len([]rune(info.Notes)); n != 1500 {
		t.Fatalf("notes %d", n)
	}
	if i2, _ := Check(nil, "o/r", "3.1.0"); i2.Newer {
		t.Fatal("same version is not newer")
	}
	if i3, _ := Check(nil, "bad repo", "1.0.0"); i3.Configured {
		t.Fatal("bad repo should be unconfigured")
	}
	if i4, err := Check(nil, "o/missing", "1.0.0"); err != nil || i4.Error == "" {
		t.Fatalf("404: %+v %v", i4, err)
	}

	dir := t.TempDir()
	target := filepath.Join(dir, "app.exe")
	os.WriteFile(target, []byte("old"), 0o755)
	next, err := Download(nil, info, target)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(next)
	if !bytes.Equal(got, exe) {
		t.Fatal("content differs")
	}

	if err = Swap(target, next); err != nil {
		t.Fatal(err)
	}
	now, _ := os.ReadFile(target)
	oldc, _ := os.ReadFile(target + ".old")
	if !bytes.Equal(now, exe) || string(oldc) != "old" {
		t.Fatal("swap wrong")
	}
	CleanupOld(target)
	if _, err := os.Stat(target + ".old"); err == nil {
		t.Fatal(".old should be removed")
	}
}

func TestDownloadRejects(t *testing.T) {
	good := fakeExe(2 << 20)
	t.Run("checksum", func(t *testing.T) {
		_, done := setup(t, good, strings.Repeat("0", 64), "")
		defer done()
		info, _ := Check(nil, "o/r", "1.0.0")
		if _, err := Download(nil, info, filepath.Join(t.TempDir(), "a.exe")); err == nil || !strings.Contains(err.Error(), "checksum") {
			t.Fatal(err)
		}
	})
	t.Run("checksum file missing or malformed", func(t *testing.T) {
		for name, sha := range map[string]string{"malformed": "not-a-checksum", "short": strings.Repeat("a", 63)} {
			_, done := setup(t, good, sha, "")
			info, _ := Check(nil, "o/r", "1.0.0")
			if _, err := Download(nil, info, filepath.Join(t.TempDir(), "a.exe")); err == nil || !strings.Contains(err.Error(), "checksum file") {
				t.Errorf("%s: %v", name, err)
			}
			done()
		}
		// a release whose .sha256 answers 404
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/sha" {
				http.NotFound(w, r)
				return
			}
			w.Write(good)
		}))
		defer srv.Close()
		oldAPI := APIBase // the release files must be on the API's host (or GitHub's)
		APIBase = srv.URL
		defer func() { APIBase = oldAPI }()
		info := &Info{URL: srv.URL + "/exe", ShaURL: srv.URL + "/sha"}
		if _, err := Download(nil, info, filepath.Join(t.TempDir(), "a.exe")); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
			t.Errorf("404: %v", err)
		}
		// a release with no .sha256 at all is not installed (nothing to check the download against)
		if _, err := Download(nil, &Info{URL: srv.URL + "/exe"}, filepath.Join(t.TempDir(), "a.exe")); err == nil || !strings.Contains(err.Error(), "no checksum") {
			t.Errorf("no checksum file: %v", err)
		}
	})
	// The checksum file is fetched first, so these need a valid one to reach the check of the program itself.
	t.Run("not a program", func(t *testing.T) {
		html := bytes.Repeat([]byte("<html>"), 400000)
		sum := sha256.Sum256(html)
		_, done := setup(t, html, hex.EncodeToString(sum[:]), "")
		defer done()
		info, _ := Check(nil, "o/r", "1.0.0")
		if _, err := Download(nil, info, filepath.Join(t.TempDir(), "a.exe")); err == nil || !strings.Contains(err.Error(), "does not look like") {
			t.Fatal(err)
		}
	})
	t.Run("too small", func(t *testing.T) {
		small := fakeExe(1000)
		sum := sha256.Sum256(small)
		_, done := setup(t, small, hex.EncodeToString(sum[:]), "")
		defer done()
		info, _ := Check(nil, "o/r", "1.0.0")
		if _, err := Download(nil, info, filepath.Join(t.TempDir(), "a.exe")); err == nil || !strings.Contains(err.Error(), "does not look like") {
			t.Fatal(err)
		}
	})
	t.Run("checksum file is read before the program", func(t *testing.T) {
		var gotExe bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/exe" {
				gotExe = true
			}
			fmt.Fprint(w, "not-a-checksum")
		}))
		defer srv.Close()
		old := APIBase
		APIBase = srv.URL
		defer func() { APIBase = old }()
		info := &Info{URL: srv.URL + "/exe", ShaURL: srv.URL + "/sha"}
		if _, err := Download(nil, info, filepath.Join(t.TempDir(), "a.exe")); err == nil || !strings.Contains(err.Error(), "checksum file") {
			t.Fatal(err)
		}
		if gotExe {
			t.Error("the program was downloaded although its checksum file is invalid")
		}
	})
	t.Run("larger than the cap", func(t *testing.T) {
		big := fakeExe(4 << 20)
		sum := sha256.Sum256(big)
		_, done := setup(t, big, hex.EncodeToString(sum[:]), "")
		defer done()
		old := maxProgram
		maxProgram = 3 << 20
		defer func() { maxProgram = old }()
		info, _ := Check(nil, "o/r", "1.0.0")
		dir := t.TempDir()
		if _, err := Download(nil, info, filepath.Join(dir, "a.exe")); err == nil || !strings.Contains(err.Error(), "larger than 3 MiB") {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "a.exe.new")); err == nil {
			t.Error("nothing may be written for a download over the cap")
		}
		maxProgram = 4 << 20 // exactly at the cap is fine
		if _, err := Download(nil, info, filepath.Join(dir, "a.exe")); err != nil {
			t.Errorf("at the cap: %v", err)
		}
	})
	t.Run("no asset", func(t *testing.T) {
		if _, err := Download(nil, &Info{}, "x"); err == nil {
			t.Fatal("should reject")
		}
	})
}

// Restore undoes Swap: the old program is back, the new file is set aside where CleanupOld finds it.
func TestRestorePutsTheOldProgramBack(t *testing.T) {
	dir := t.TempDir()
	exe, next := filepath.Join(dir, "a.exe"), filepath.Join(dir, "a.exe.new")
	os.WriteFile(exe, []byte("old"), 0o755)
	os.WriteFile(next, []byte("new"), 0o755)
	if err := Restore(exe); err == nil {
		t.Fatal("nothing was swapped: nothing to restore")
	}
	if err := Swap(exe, next); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Fatal("the new program must be in place after the swap")
	}
	if err := Restore(exe); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Fatal("old program must be back")
	}
	if b, _ := os.ReadFile(exe + ".new"); string(b) != "new" {
		t.Fatal("the new file is set aside")
	}
	CleanupOld(exe)
	for _, left := range []string{exe + ".new", exe + ".old"} {
		if _, err := os.Stat(left); err == nil {
			t.Fatalf("%s left behind", filepath.Base(left))
		}
	}
}

func TestAssetFor(t *testing.T) {
	cases := map[[2]string]string{
		{"windows", "amd64"}: "MPRP.exe",
		{"linux", "amd64"}:   "MPRP-linux-amd64",
		{"linux", "arm64"}:   "MPRP-linux-arm64",
		{"linux", "386"}:     "",
		{"darwin", "arm64"}:  "", // an app bundle: the release page is offered instead
		{"freebsd", "amd64"}: "",
	}
	for in, want := range cases {
		if got := AssetFor(in[0], in[1]); got != want {
			t.Errorf("AssetFor(%s, %s) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

// Where the program cannot install a release itself, Check still reports it, with only the page to go to.
func TestCheckWithoutAsset(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v3.1.0","html_url":"https://example/rel","assets":[{"name":"MPRP.exe","browser_download_url":"x"}]}`)
	}))
	defer srv.Close()
	old, oldAPI := Asset, APIBase
	Asset, APIBase = "", srv.URL
	defer func() { Asset, APIBase = old, oldAPI }()
	info, err := Check(nil, "o/r", "3.0.0")
	if err != nil || !info.Newer || info.CanInstall || info.URL != "" || info.Page != "https://example/rel" {
		t.Fatalf("got %+v, %v", info, err)
	}
	if _, err := Download(nil, info, filepath.Join(t.TempDir(), "x")); err == nil || !strings.Contains(err.Error(), "release page") {
		t.Errorf("Download should point to the release page, got %v", err)
	}
}

// GitHub's API limits unauthenticated checks per internet address; the website then tells the latest version.
func TestCheckFallsBackToTheWebsite(t *testing.T) {
	webOK := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/releases/latest": // the API, out of checks
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", "1791593604")
			w.WriteHeader(403)
			fmt.Fprint(w, `{"message":"API rate limit exceeded"}`)
		case "/o/r/releases/latest": // the website
			if !webOK {
				w.WriteHeader(500)
				return
			}
			http.Redirect(w, r, "/o/r/releases/tag/v3.1.0", http.StatusFound)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	oldAPI, oldWeb := APIBase, WebBase
	APIBase, WebBase = srv.URL, srv.URL
	defer func() { APIBase, WebBase = oldAPI, oldWeb }()

	info, err := Check(nil, "o/r", "3.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if !info.Newer || info.Latest != "3.1.0" || !info.CanInstall || info.Page != srv.URL+"/o/r/releases/tag/v3.1.0" ||
		info.URL != srv.URL+"/o/r/releases/download/v3.1.0/MPRP.exe" || info.ShaURL != info.URL+".sha256" {
		t.Fatalf("got %+v", info)
	}
	if info, err := Check(nil, "o/r", "3.1.0"); err != nil || info.Newer {
		t.Fatalf("up to date: %+v %v", info, err)
	}

	webOK = false
	_, err = Check(nil, "o/r", "3.0.0")
	if err == nil || !strings.Contains(err.Error(), "limits how often") || strings.Contains(err.Error(), "403") {
		t.Fatalf("both refused: %v", err)
	}
	if want := "; try again after " + time.Unix(1791593604, 0).Format("15:04") + "."; !strings.HasSuffix(err.Error(), want) {
		t.Fatalf("the reset time is named: %v, want the end %q", err, want)
	}
}

func TestWhatsNew(t *testing.T) {
	notes := "## MPRP 9.9.9\r\n\r\n**Sample feature.**\r\n\r\n- One thing.\r\n- Another.\r\n\r\n### Get it\r\n- Download it.\r\n\r\n### Good to know\r\n- More."
	if got := whatsNew(notes); got != "**Sample feature.**\n\n- One thing.\n- Another." {
		t.Errorf("got %q", got)
	}
	if got := whatsNew("## Title\n\nText.\n\n> **Banner.** Words.\n\n### Get it\n"); got != "Text." {
		t.Errorf("banner: %q", got)
	}
	for _, plain := range []string{"test release", "Line one\nLine two", "### Only a section"} {
		if got := whatsNew(plain); got != plain {
			t.Errorf("%q became %q", plain, got)
		}
	}
}

// An automatic update only restarts the program when that interrupts nobody: nothing shown on Discord (a cleared
// pause counts as nothing) and no settings window open.
func TestQuietMoment(t *testing.T) {
	for _, c := range []struct {
		name                  string
		windows               int32
		playing, pauseCleared bool
		want                  bool
	}{
		{"nothing shown", 0, false, false, true},
		{"playing", 0, true, false, false},
		{"paused", 0, true, false, false},
		{"a pause that was cleared", 0, true, true, true},
		{"a window is open", 1, false, false, false},
	} {
		if got := QuietMoment(c.windows, c.playing, c.pauseCleared); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// An update installs itself only with both switches on, a newer version the program can install, and not the version
// that was installed and did not start.
func TestAutoEnabled(t *testing.T) {
	newer := &Info{Newer: true, CanInstall: true, Latest: "9.9.9"}
	for _, c := range []struct {
		name         string
		checks, auto bool
		i            *Info
		failed       string
		want         bool
	}{
		{"checks off", false, true, newer, "", false},
		{"auto off", true, false, newer, "", false},
		{"nothing newer", true, true, nil, "", false},
		{"cannot install", true, true, &Info{Newer: true, Latest: "9.9.9"}, "", false},
		{"the failed version", true, true, newer, "9.9.9", false},
		{"an older failed version", true, true, newer, "9.9.8", true},
		{"all on", true, true, newer, "", true},
	} {
		if got := AutoEnabled(c.checks, c.auto, c.i, c.failed); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// The marker an automatic update leaves is read once.
func TestAutoMarker(t *testing.T) {
	dir := t.TempDir()
	if from := TakeAutoMarker(dir); from != "" {
		t.Fatalf("no marker: %q", from)
	}
	os.WriteFile(filepath.Join(dir, AutoMarker), []byte("0.9.1\n"), 0o644)
	if from := TakeAutoMarker(dir); from != "0.9.1" {
		t.Fatalf("marker: %q", from)
	}
	if from := TakeAutoMarker(dir); from != "" {
		t.Fatalf("read twice: %q", from)
	}
}

// The check by itself follows the wall clock: due at once when none went out yet, six hours after one that
// answered, half an hour after one that failed, and at once when the clock was set far back.
func TestCheckIsDueByTheWallClock(t *testing.T) {
	var u Schedule
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	if !u.Due(now) {
		t.Fatal("no check went out yet: due")
	}
	u.Checked(now, true)
	for _, c := range []struct {
		after time.Duration
		want  bool
	}{
		{time.Minute, false},
		{CheckEvery - time.Minute, false},
		{CheckEvery, true},
		{48 * time.Hour, true},            // the computer slept for two days
		{-time.Hour, false},               // summer time ends, or a small correction
		{-(CheckEvery + time.Hour), true}, // the clock was set back by more than a wait
	} {
		if got := u.Due(now.Add(c.after)); got != c.want {
			t.Errorf("%v after a check that answered: due %v, want %v", c.after, got, c.want)
		}
	}
	u.Checked(now, false)
	if u.Due(now.Add(CheckRetry-time.Minute)) || !u.Due(now.Add(CheckRetry)) {
		t.Fatal("a check that failed is tried again after CheckRetry, not sooner")
	}
}

// The check at the start is tried again after each wait while it fails, and no more once it answers.
func TestFirstCheckIsTriedAgain(t *testing.T) {
	waits := []time.Duration{time.Second, time.Minute}
	for _, c := range []struct {
		fails     int // how many checks fail before one answers
		wantCalls int
		wantSlept time.Duration
		wantErr   bool
	}{
		{0, 1, 0, false},
		{1, 2, time.Second, false},
		{2, 3, time.Second + time.Minute, false},
		{9, 3, time.Second + time.Minute, true},
	} {
		calls, slept := 0, time.Duration(0)
		err := TryCheck(func() error {
			calls++
			if calls <= c.fails {
				return errors.New("no network")
			}
			return nil
		}, waits, func(d time.Duration) { slept += d })
		if calls != c.wantCalls || slept != c.wantSlept || (err != nil) != c.wantErr {
			t.Errorf("%d failing: %d checks, slept %v, error %v", c.fails, calls, slept, err)
		}
	}
}
