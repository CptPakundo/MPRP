package winsys

import (
	"bufio"
	"strings"
	"testing"
)

func TestOsReleaseName(t *testing.T) {
	text := "NAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nPRETTY_NAME=\"Ubuntu 24.04.1 LTS\"\nID=ubuntu\n"
	if got := osReleaseName(bufio.NewScanner(strings.NewReader(text))); got != "Ubuntu 24.04.1 LTS" {
		t.Errorf("got %q", got)
	}
	if got := osReleaseName(bufio.NewScanner(strings.NewReader("PRETTY_NAME=Arch Linux\n"))); got != "Arch Linux" {
		t.Errorf("unquoted: %q", got)
	}
	if got := osReleaseName(bufio.NewScanner(strings.NewReader("ID=x\n"))); got != "" {
		t.Errorf("missing: %q", got)
	}
}
