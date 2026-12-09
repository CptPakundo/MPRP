package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strings"

	"github.com/CptPakundo/MPRP/internal/remote"
)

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
