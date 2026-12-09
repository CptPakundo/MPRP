package winsys

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/CptPakundo/MPRP/internal/proc"
)

// settingsWindowSize is the size of the whole settings window (width,height): about 35 px of the height is the title
// bar and the border, so the page gets about 660 x 765.
const settingsWindowSize = "660,800"

// findBrowser returns Edge/Chrome/Brave/Vivaldi if installed.
func findBrowser() string {
	if !IsWindows {
		return findBrowserUnix()
	}
	var bases []string
	for _, v := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		if p := os.Getenv(v); p != "" {
			bases = append(bases, p)
		}
	}
	rel := [][]string{
		{"Microsoft", "Edge", "Application", "msedge.exe"},
		{"Google", "Chrome", "Application", "chrome.exe"},
		{"BraveSoftware", "Brave-Browser", "Application", "brave.exe"},
		{"Vivaldi", "Application", "vivaldi.exe"},
		{"Chromium", "Application", "chrome.exe"},
	}
	for _, r := range rel {
		for _, b := range bases {
			p := filepath.Join(append([]string{b}, r...)...)
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

func start(c *exec.Cmd) bool {
	if c.Start() != nil {
		return false
	}
	go c.Wait()
	return true
}

// OpenWindow shows the page in an app-style window (no tabs or address bar) when Edge/Chrome is there, else in the
// default browser. It returns "app", "browser" or "" (nothing could be started). With a profileDir the window
// gets a browser profile of its own, so the user's regular profile is left alone and no background browser outlives
// the window; CloseWindowBrowser(profileDir) ends it. MPRP_BROWSER names the browser to use instead, or "none".
func OpenWindow(url, profileDir string) string {
	b := findBrowser()
	switch v := os.Getenv("MPRP_BROWSER"); v {
	case "":
	case "none":
		return "" // no window (a computer without a screen, a test)
	default:
		b = v // a browser of the user's choice; it has to understand --app
	}
	if macApp && os.Getenv("MPRP_BROWSER") == "" && openNativeWindow(url) {
		return "app" // the macOS app shows the page in a window of its own
	}
	if b != "" {
		args := []string{"--app=" + url, "--window-size=" + settingsWindowSize}
		if profileDir != "" {
			prepareProfile(profileDir)
			args = append(args, "--user-data-dir="+profileDir, "--no-first-run", "--no-default-browser-check", "--disable-background-mode", "--disable-features=msStartupBoost")
		}
		if start(proc.DetachVisible(exec.Command(b, args...))) {
			return "app"
		}
	}
	if OpenURL(url) {
		return "browser"
	}
	return ""
}

// webAddress says whether u is an http or https address with a host.
func webAddress(u string) bool {
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != ""
}

// OpenFolder shows a folder in Explorer (macOS: the Finder; Linux: the file manager).
func OpenFolder(dir string) {
	switch {
	case IsWindows:
		start(proc.DetachVisible(exec.Command("explorer.exe", dir)))
	case runtime.GOOS == "darwin":
		start(proc.Detach(exec.Command("open", dir)))
	default:
		start(proc.Detach(exec.Command("xdg-open", dir)))
	}
}

// OpenURL shows a web page in the default browser (the sign-ins of Plex and Stremio, where the user is likely signed in already).
// Only http and https addresses are opened: the system would otherwise run any other scheme or a file path.
func OpenURL(u string) bool {
	if !webAddress(u) {
		return false
	}
	switch {
	case IsWindows:
		return start(proc.Hide(exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", u)))
	case runtime.GOOS == "darwin":
		return start(proc.Detach(exec.Command("open", u)))
	}
	return start(proc.Detach(exec.Command("xdg-open", u)))
}

// findBrowserUnix finds a browser that can show the settings as an app window (Chrome, Edge, Brave, Vivaldi,
// Chromium). Firefox cannot, and a Snap-packaged browser may not use a profile in a hidden folder, so those are left
// to the default browser.
func findBrowserUnix() string {
	if runtime.GOOS == "darwin" {
		home, _ := os.UserHomeDir()
		for _, app := range []string{"Google Chrome", "Microsoft Edge", "Brave Browser", "Vivaldi", "Chromium"} {
			for _, base := range []string{"/Applications", filepath.Join(home, "Applications")} {
				p := filepath.Join(base, app+".app", "Contents", "MacOS", app)
				if _, err := os.Stat(p); err == nil {
					return p
				}
			}
		}
		return ""
	}
	for _, name := range []string{"google-chrome-stable", "google-chrome", "microsoft-edge-stable", "microsoft-edge",
		"brave-browser", "vivaldi-stable", "vivaldi", "chromium", "chromium-browser"} {
		p, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		if strings.HasPrefix(p, "/snap/") {
			continue
		}
		return p
	}
	return ""
}
