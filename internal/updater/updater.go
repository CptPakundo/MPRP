// Package updater updates the program from GitHub Releases. Publish a release whose tag is a version ("v1.2.0")
// with the program for each system (MPRP.exe, MPRP-linux-amd64, ...; see AssetFor) and a .sha256 next
// to each (without one the app only links to the release); the app offers it, downloads it and swaps itself in. The
// files must come from GitHub (see allowedHost). On macOS it only offers the release page.
package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CptPakundo/MPRP/internal/remote"
)

// Asset is the file a release has to carry for this system to update itself ("" where it does not: on macOS the
// program is an app bundle, and the user is sent to the release page instead).
var Asset = AssetFor(runtime.GOOS, runtime.GOARCH)

// AssetFor names the release file of a system: MPRP.exe, MPRP-linux-amd64, ...
func AssetFor(goos, goarch string) string {
	switch {
	case goos == "windows":
		return "MPRP.exe"
	case goos == "linux" && (goarch == "amd64" || goarch == "arm64"):
		return "MPRP-linux-" + goarch
	}
	return ""
}

// APIBase is GitHub's API root, and WebBase its website (tests point both elsewhere).
var (
	APIBase = "https://api.github.com"
	WebBase = "https://github.com"
)

// Limits of the update check and download.
const (
	// checkWait is how long one update check (the API or the website) may take.
	checkWait = 10 * time.Second
	// downloadWait is how long the whole download (the checksum and the program) may take.
	downloadWait = 10 * time.Minute
	// maxReleaseJSON is the most bytes of the release answer that are read.
	maxReleaseJSON = 8 << 20
	// maxChecksumFile is the most bytes of the checksum file that are read.
	maxChecksumFile = 4096
	// maxNotesRunes is how many characters of the release notes are kept.
	maxNotesRunes = 1500
	// maxRedirects is how many redirects a download follows.
	maxRedirects = 10
)

var reTagPath = regexp.MustCompile(`/releases/tag/([^/?#]+)$`)

// checkWeb finds the latest release through the website instead of the API: its "latest release" address redirects
// to the release's tag, and the files of a release have fixed addresses. There are no release notes this way.
func checkWeb(client *http.Client, repo, current string) (*Info, error) {
	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx, cancel := context.WithTimeout(context.Background(), checkWait)
	defer cancel()
	res, err := get(ctx, &noRedirect, WebBase+"/"+repo+"/releases/latest", "", "")
	if err != nil {
		return nil, err
	}
	res.Body.Close()
	m := reTagPath.FindStringSubmatch(res.Header.Get("Location"))
	if res.StatusCode < 300 || res.StatusCode > 399 || m == nil || parseVersion(m[1]) == nil {
		return nil, fmt.Errorf("no release found on the website (HTTP %d)", res.StatusCode)
	}
	tag := m[1]
	latest := trimV(tag)
	info := &Info{Configured: true, Current: current, Latest: latest, Newer: Compare(current, latest) < 0,
		Page: WebBase + "/" + repo + "/releases/tag/" + tag}
	if Asset != "" {
		info.URL = WebBase + "/" + repo + "/releases/download/" + tag + "/" + Asset
		info.ShaURL = info.URL + ".sha256"
		info.CanInstall = true
	}
	return info, nil
}

// minSize is the smallest believable program (guards against saving an error page as the program).
const minSize = 1024 * 1024

// Magic is how a program file of this system starts ("MZ" on Windows, "\x7fELF" on Linux); Download insists on it.
var Magic = map[string]string{"windows": "MZ", "linux": "\x7fELF"}[runtime.GOOS]

// Info is the answer of Check (the shape the settings window reads).
type Info struct {
	Configured bool   `json:"configured"`
	Error      string `json:"error,omitempty"`
	Current    string `json:"current,omitempty"`
	Latest     string `json:"latest,omitempty"`
	Newer      bool   `json:"newer"`
	Notes      string `json:"notes,omitempty"`
	URL        string `json:"url,omitempty"`
	ShaURL     string `json:"shaUrl,omitempty"`
	Page       string `json:"page,omitempty"`
	// CanInstall is true when the program can install the release itself; otherwise the window links to Page.
	CanInstall bool `json:"canInstall"`
}

// versionParts is the number of numbers in a version: major.minor.patch.
const versionParts = 3

type version struct {
	n   [versionParts]int
	pre string
}

var reVersion = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?`)

func parseVersion(v string) *version {
	m := reVersion.FindStringSubmatch(trimV(strings.TrimSpace(v)))
	if m == nil {
		return nil
	}
	out := &version{pre: m[4]}
	for i := 0; i < versionParts; i++ {
		out.n[i], _ = strconv.Atoi(m[i+1])
	}
	return out
}

// Compare returns -1 / 0 / 1; a pre-release ("1.2.0-beta") sorts before its release. Unparseable versions are equal.
func Compare(a, b string) int {
	x, y := parseVersion(a), parseVersion(b)
	if x == nil || y == nil {
		return 0
	}
	for i := 0; i < versionParts; i++ {
		if x.n[i] != y.n[i] {
			if x.n[i] < y.n[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case x.pre == y.pre:
		return 0
	case x.pre == "":
		return 1
	case y.pre == "":
		return -1
	case x.pre < y.pre:
		return -1
	}
	return 1
}

var reRepo = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)

// get sends a GET request for url with the program's user agent (and the Accept header when given).
// A non-empty etag makes it a conditional request.
func get(ctx context.Context, client *http.Client, addr, accept, etag string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", addr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MPRP")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	return client.Do(req)
}

// lastAnswer is the last successful "latest release" answer for an address, with its ETag; kept for this process only.
type lastAnswer struct {
	etag string
	info Info
}

var (
	answersMu sync.Mutex
	answers   = map[string]lastAnswer{}
)

// lastRelease returns a copy of the kept answer for api (nil when there is none) and its ETag.
func lastRelease(api string) (*Info, string) {
	answersMu.Lock()
	defer answersMu.Unlock()
	a, ok := answers[api]
	if !ok {
		return nil, ""
	}
	info := a.info
	return &info, a.etag
}

func keepRelease(api, etag string, info *Info) {
	answersMu.Lock()
	defer answersMu.Unlock()
	answers[api] = lastAnswer{etag: etag, info: *info}
}

// trimV drops the "v" of a tag such as "v1.2.0".
func trimV(s string) string {
	if len(s) > 0 && (s[0] == 'v' || s[0] == 'V') {
		return s[1:]
	}
	return s
}

// Check asks GitHub for the latest release of repo ("owner/repo").
func Check(client *http.Client, repo, current string) (*Info, error) {
	if !reRepo.MatchString(repo) {
		return &Info{Configured: false}, nil
	}
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(context.Background(), checkWait)
	defer cancel()
	api := APIBase + "/repos/" + repo + "/releases/latest"
	cached, etag := lastRelease(api)
	res, err := get(ctx, client, api, "application/vnd.github+json", etag)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified && cached != nil {
		// unchanged since the last answer; a 304 does not count against GitHub's rate limit
		cached.Current, cached.Newer = current, Compare(current, cached.Latest) < 0
		return cached, nil
	}
	if res.StatusCode == http.StatusNotFound {
		return &Info{Configured: true, Error: "No releases published there yet."}, nil
	}
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests {
		return rateLimitedCheck(client, repo, current, res)
	}
	if !remote.OK(res.StatusCode) {
		return nil, fmt.Errorf("GitHub answered HTTP %d", res.StatusCode)
	}
	info, err := decodeRelease(res.Body, current)
	if err != nil {
		return nil, err
	}
	if tag := res.Header.Get("ETag"); tag != "" {
		keepRelease(api, tag, info)
	}
	return info, nil
}

// rateLimitedCheck answers a check that the API refused (403 or 429): it asks the website instead, and only when that
// fails too says that GitHub refused, with the time the limit resets when GitHub named it.
func rateLimitedCheck(client *http.Client, repo, current string, res *http.Response) (*Info, error) {
	// GitHub's API allows 60 checks an hour per internet address without an account, shared by every program
	// and person behind it; the website has no such limit.
	if info, err := checkWeb(client, repo, current); err == nil {
		return info, nil
	}
	msg := "GitHub refused the check for now (it limits how often one internet address may ask)"
	if reset, err := strconv.ParseInt(res.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil && reset > 0 {
		msg += "; try again after " + time.Unix(reset, 0).Format("15:04")
	}
	return nil, errors.New(msg + ".")
}

// decodeRelease reads the API's release answer into the update offer: the version, its notes (cut to maxNotesRunes)
// and this system's program and checksum files.
func decodeRelease(body io.Reader, current string) (*Info, error) {
	var rel struct {
		TagName string `json:"tag_name"`
		Body    string `json:"body"`
		HTMLURL string `json:"html_url"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(body, maxReleaseJSON)).Decode(&rel); err != nil {
		return nil, err
	}
	latest := trimV(rel.TagName)
	info := &Info{Configured: true, Current: current, Latest: latest, Newer: Compare(current, latest) < 0, Page: rel.HTMLURL}
	notes := []rune(whatsNew(rel.Body))
	if len(notes) > maxNotesRunes {
		notes = notes[:maxNotesRunes]
	}
	info.Notes = string(notes)
	for _, a := range rel.Assets {
		switch {
		case Asset == "":
		case a.Name == Asset:
			info.URL = a.URL
		case a.Name == Asset+".sha256":
			info.ShaURL = a.URL
		}
	}
	info.CanInstall = info.URL != "" && info.ShaURL != "" // a release without a checksum is offered on its page only
	return info, nil
}

var reSHA256 = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// maxProgram is the most Download reads of a program file: the program is about 8 MB, so this is generous, and a
// wrong or hostile address cannot fill the memory or the disk.
var maxProgram int64 = 64 << 20

// mibShift turns a byte count into MiB (a right shift by 20 divides by 1024*1024).
const mibShift = 20

// allowedHost says whether a release file may be fetched from u: an https address on GitHub (github.com, or a
// *.githubusercontent.com host where release files are served from), or an address on the host of APIBase or WebBase
// with the same scheme as that base (tests and the fake update server point both at 127.0.0.1 over plain http).
func allowedHost(u *url.URL) bool {
	if u.User != nil {
		return false
	}
	for _, base := range []string{APIBase, WebBase} {
		if b, err := url.Parse(base); err == nil && b.Host != "" && strings.EqualFold(u.Host, b.Host) && u.Scheme == b.Scheme {
			return true
		}
	}
	if u.Scheme != "https" || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "github.com" || strings.HasSuffix(h, ".githubusercontent.com")
}

// checkAddress refuses a download address that allowedHost does not accept; the error names the host.
func checkAddress(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("The release has an invalid download address, so it was not installed.")
	}
	if !allowedHost(u) {
		return fmt.Errorf("The release points to %s, which is not GitHub, so it was not installed.", u.Host)
	}
	return nil
}

// Download fetches the new program next to exe (as exe+".new") and returns its path. The checksum file comes first
// (a release without a valid one is refused before the program is downloaded); both addresses must be on GitHub.
func Download(client *http.Client, info *Info, exe string) (string, error) {
	if err := checkReleaseFiles(info); err != nil {
		return "", err
	}
	if client == nil {
		client = http.DefaultClient
	}
	client = staysOnGitHub(client)

	ctx, cancel := context.WithTimeout(context.Background(), downloadWait)
	defer cancel()
	want, err := fetchChecksum(ctx, client, info.ShaURL)
	if err != nil {
		return "", err
	}
	buf, err := fetchProgram(ctx, client, info.URL)
	if err != nil {
		return "", err
	}
	if err := verifyProgram(buf, want); err != nil {
		return "", err
	}
	next := exe + ".new"
	if err := os.WriteFile(next, buf, 0o755); err != nil {
		return "", err
	}
	return next, nil
}

// checkReleaseFiles refuses a release that has no program file or no checksum file, or whose addresses are not on
// GitHub.
func checkReleaseFiles(info *Info) error {
	if info == nil || info.URL == "" {
		if Asset == "" {
			return errors.New("Download the new version from its release page.")
		}
		return fmt.Errorf("The release has no %s file.", Asset)
	}
	if info.ShaURL == "" {
		return errors.New("The release has no checksum file, so the download was not installed. Get it from the release page.")
	}
	for _, a := range []string{info.URL, info.ShaURL} {
		if err := checkAddress(a); err != nil {
			return err
		}
	}
	return nil
}

// staysOnGitHub returns a copy of client whose redirects must stay on an allowed host too (GitHub sends release files
// on to its content host).
func staysOnGitHub(client *http.Client) *http.Client {
	c := *client
	prev := c.CheckRedirect
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !allowedHost(req.URL) {
			return fmt.Errorf("The download was redirected to %s, which is not GitHub, so it was not installed.", req.URL.Host)
		}
		if prev != nil {
			return prev(req, via)
		}
		if len(via) >= maxRedirects {
			return fmt.Errorf("stopped after %d redirects", maxRedirects)
		}
		return nil
	}
	return &c
}

// fetchChecksum reads the program's SHA-256 (lower case) from its checksum file.
func fetchChecksum(ctx context.Context, client *http.Client, shaURL string) (string, error) {
	sres, err := get(ctx, client, shaURL, "", "")
	if err != nil {
		return "", err
	}
	defer sres.Body.Close()
	if sres.StatusCode != http.StatusOK {
		return "", fmt.Errorf("The checksum file could not be fetched (HTTP %d), so the download was not installed.", sres.StatusCode)
	}
	txt, _ := io.ReadAll(io.LimitReader(sres.Body, maxChecksumFile))
	f := strings.Fields(string(txt))
	if len(f) == 0 || !reSHA256.MatchString(f[0]) {
		return "", errors.New("The checksum file is not valid, so the download was not installed.")
	}
	return strings.ToLower(f[0]), nil
}

// fetchProgram downloads the program file, refusing one larger than maxProgram.
func fetchProgram(ctx context.Context, client *http.Client, fileURL string) ([]byte, error) {
	res, err := get(ctx, client, fileURL, "", "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if !remote.OK(res.StatusCode) {
		return nil, fmt.Errorf("Download failed (HTTP %d)", res.StatusCode)
	}
	tooBig := fmt.Errorf("The download is larger than %d MiB, so it was not installed.", maxProgram>>mibShift)
	if res.ContentLength > maxProgram {
		return nil, tooBig
	}
	buf, err := io.ReadAll(io.LimitReader(res.Body, maxProgram+1))
	if err != nil {
		return nil, err
	}
	if int64(len(buf)) > maxProgram {
		return nil, tooBig
	}
	return buf, nil
}

// verifyProgram checks that the download looks like a program for this system and matches its checksum.
func verifyProgram(buf []byte, want string) error {
	if len(buf) < minSize || !bytes.HasPrefix(buf, []byte(Magic)) {
		if runtime.GOOS == "linux" {
			return errors.New("The downloaded file does not look like a Linux program.")
		}
		return errors.New("The downloaded file does not look like a Windows program.")
	}
	sum := sha256.Sum256(buf)
	if want != hex.EncodeToString(sum[:]) {
		return errors.New("The download is corrupted (checksum mismatch).")
	}
	return nil
}

// Swap puts the new program file next in exe's place and keeps the running one as exe + ".old" (Windows lets a
// running program's file be renamed). The caller starts the new copy; until that copy has shown that it runs, Restore
// can put the old one back.
func Swap(exe, next string) error {
	old := exe + ".old"
	_ = os.Remove(old) // leftover from a previous update; if it is still locked the rename below fails loudly
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(next, exe); err != nil {
		_ = os.Rename(old, exe)
		return err
	}
	return nil
}

// Restore undoes Swap: the new program file is moved aside (as exe + ".new", which CleanupOld removes later) and the
// old one is back at exe. A new copy that still runs must have been ended first, or its file cannot be moved.
func Restore(exe string) error {
	old := exe + ".old"
	if _, err := os.Stat(old); err != nil {
		return err
	}
	_ = os.Remove(exe + ".new")
	if err := os.Rename(exe, exe+".new"); err != nil {
		return err
	}
	if err := os.Rename(old, exe); err != nil {
		_ = os.Rename(exe+".new", exe) // better the new file than none
		return err
	}
	return nil
}

// CleanupOld removes the leftovers of an update.
func CleanupOld(exe string) {
	_ = os.Remove(exe + ".old")
	_ = os.Remove(exe + ".new")
}

// whatsNew is the part of a release's notes about the release itself, for the Updates tab: without the title line,
// and up to the first "###" section (how to get it, notes for every release) or quoted banner. Notes without that
// shape are kept whole.
func whatsNew(body string) string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var out []string
	titled := false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if !titled && t != "" {
			titled = true
			if strings.HasPrefix(t, "# ") || strings.HasPrefix(t, "## ") {
				continue
			}
		}
		if strings.HasPrefix(t, "### ") || strings.HasPrefix(t, "> ") {
			break
		}
		out = append(out, l)
	}
	if s := strings.TrimSpace(strings.Join(out, "\n")); s != "" {
		return s
	}
	return strings.TrimSpace(body)
}
