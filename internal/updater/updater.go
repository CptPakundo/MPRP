// Package updater updates the program from GitHub Releases. Publish a release whose tag is a version ("v1.2.0")
// with the program for each system (MPRP.exe, MPRP-linux-amd64, ...; see AssetFor) and a .sha256 next
// to each (without one the app only links to the release); the app offers it, downloads it and swaps itself in. The
// files must come from GitHub (see allowedHost). On macOS it only offers the release page.
package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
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

// How a file operation of Swap or Restore that another process holds for a moment is retried. A scan of a program
// that has just started or been written lets go within a fraction of a second; 10 tries 200 ms apart (about 2 seconds
// in all) cover that with room to spare, and still fail fast enough when something really holds the file.
const (
	lockTries = 10
	lockWait  = 200 * time.Millisecond
)

// The file operations of Swap and Restore, the lock check and the pause between tries; tests replace them.
var (
	renameFile  = os.Rename
	removeFile  = os.Remove
	isTransient = isLockError
	pause       = time.Sleep
)

// retryLocked runs op, and again after lockWait while it fails with a transient lock, up to lockTries times in all.
// Any other error, or the last one, is returned at once.
func retryLocked(op func() error) error {
	for try := 1; ; try++ {
		err := op()
		if err == nil || try == lockTries || !isTransient(err) {
			return err
		}
		pause(lockWait)
	}
}

func moveFile(from, to string) error {
	return retryLocked(func() error { return renameFile(from, to) })
}

// Swap puts the new program file next in exe's place and keeps the running one as exe + ".old" (Windows lets a
// running program's file be renamed). The caller starts the new copy; until that copy has shown that it runs, Restore
// can put the old one back.
func Swap(exe, next string) error {
	old := exe + ".old"
	// a leftover from a previous update; if it stays locked, the rename below fails loudly
	_ = retryLocked(func() error { return removeFile(old) })
	if err := moveFile(exe, old); err != nil {
		return err
	}
	if err := moveFile(next, exe); err != nil {
		return errors.Join(err, rollback(moveFile(old, exe), "the old program file could not be put back"))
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
	_ = retryLocked(func() error { return removeFile(exe + ".new") })
	if err := moveFile(exe, exe+".new"); err != nil {
		return err
	}
	if err := moveFile(old, exe); err != nil {
		// better the new file than none
		return errors.Join(err, rollback(moveFile(exe+".new", exe), "the new program file could not be put back"))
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

// QuietMoment says whether restarting into a new version interrupts nobody: windows is how many settings windows are
// open, playing whether something is shown on Discord, and pauseCleared whether a pause was cleared (that counts as
// nothing shown).
func QuietMoment(windows int32, playing, pauseCleared bool) bool {
	return windows == 0 && (!playing || pauseCleared)
}

// AutoEnabled says whether the update i installs itself: "Check for updates automatically" (checks) and "Install
// updates automatically" (auto) are on, i is a newer version the program can install, and it is not the version failed
// (the one that was installed and did not start: it is not tried by itself again).
func AutoEnabled(checks, auto bool, i *Info, failed string) bool {
	return checks && auto && i != nil && i.CanInstall && i.Latest != failed
}

const (
	// CheckEvery is how often the program looks for a newer version while it runs. One small request: GitHub answers
	// "unchanged" to all but the first after a release.
	CheckEvery = 6 * time.Hour
	// CheckRetry is how long a check that failed (no network) waits for its next try.
	CheckRetry = 30 * time.Minute
	// CheckLook is how often the program looks at the clock for that. It reads the wall clock rather than counting
	// six hours itself: a timer does not count the same on every system while the computer sleeps, and a laptop that
	// sleeps most of the day would otherwise go days without a check.
	CheckLook = 10 * time.Minute
	// clockSlack is how much further away than CheckEvery a booked check may be before the clock counts as set back.
	clockSlack = 2 * time.Hour
)

// FirstRetries are the waits before the check at the start is tried again: a copy started at login may have no
// network yet. A variable only because Go has no constant slices; nothing assigns it.
var FirstRetries = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute}

// Schedule books when the next check by itself is due (wall clock; the zero value: now).
type Schedule struct {
	mu   sync.Mutex
	next time.Time
}

// Checked books a check that went out at now: the next one by itself is due CheckEvery later, or CheckRetry later
// when it failed.
func (s *Schedule) Checked(now time.Time, ok bool) {
	wait := CheckEvery
	if !ok {
		wait = CheckRetry
	}
	s.mu.Lock()
	s.next = now.Round(0).Add(wait) // Round(0): the wall clock alone
	s.mu.Unlock()
}

// Due says whether a check by itself is due at now: none went out yet, its time has come, or the clock was set far
// back (the time booked is then further away than a wait can be; the two hours leave the end of summer time alone).
func (s *Schedule) Due(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now = now.Round(0)
	return !now.Before(s.next) || s.next.Sub(now) > CheckEvery+clockSlack
}

// TryCheck runs check, and again after each of waits while it fails; it gives the last error.
func TryCheck(check func() error, waits []time.Duration, sleep func(time.Duration)) error {
	err := check()
	for _, w := range waits {
		if err == nil {
			break
		}
		sleep(w)
		err = check()
	}
	return err
}

// AutoMarker is the file an automatic update leaves in the data folder for the new copy: it then starts in the
// background (no window) and says once that it was updated. It holds the version it was updated from.
const AutoMarker = "auto-updated"

// TakeAutoMarker reads and removes the marker in dir; it returns the version updated from, or "".
func TakeAutoMarker(dir string) string {
	p := filepath.Join(dir, AutoMarker)
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	_ = os.Remove(p)
	return strings.TrimSpace(string(b))
}

// FailedMarker is the file in the data folder that names a version that was installed and did not start. That
// version is not installed by itself again (a newer one is); an update that starts removes the file.
const FailedMarker = "update-failed"

// FailedVersion is the version FailedMarker names in dir, or "".
func FailedVersion(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, FailedMarker))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// rollback names a failed undo (err from the move that was meant to put a file back, what says which); nil when it
// worked.
func rollback(err error, what string) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", what, err)
}
