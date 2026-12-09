package winsys

import (
	"bufio"
	"os"
	"runtime"
	"strings"

	"github.com/CptPakundo/MPRP/internal/proc"
)

// SystemInfo describes the operating system for diagnostics (no user or machine names).
func SystemInfo() string {
	if !IsWindows {
		return unixSystemInfo()
	}
	if v := strings.TrimSpace(proc.Run("cmd.exe", "/c", "ver").Stdout); v != "" {
		return v
	}
	return runtime.GOOS + "/" + runtime.GOARCH
}

// unixSystemInfo names the system without user or machine names: "macOS 15.1 (arm64)", "Ubuntu 24.04.1 LTS (amd64)".
func unixSystemInfo() string {
	if runtime.GOOS == "darwin" {
		if v := strings.TrimSpace(proc.Run("sw_vers", "-productVersion").Stdout); v != "" {
			return "macOS " + v + " (" + runtime.GOARCH + ")"
		}
	}
	if f, err := os.Open("/etc/os-release"); err == nil {
		defer f.Close()
		if name := osReleaseName(bufio.NewScanner(f)); name != "" {
			return name + " (" + runtime.GOARCH + ")"
		}
	}
	return runtime.GOOS + "/" + runtime.GOARCH
}

// osReleaseName reads PRETTY_NAME from os-release.
func osReleaseName(sc *bufio.Scanner) string {
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "PRETTY_NAME="); ok {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}
