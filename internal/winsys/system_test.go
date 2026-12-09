package winsys

import (
	"bufio"
	"bytes"
	"image/png"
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

// The macOS menu bar icon with the update dot: the dot is solid, a gap sets it apart from the square, and the rest
// of the icon is the plain one.
func TestMenuBarIconDot(t *testing.T) {
	plain, dotted := menuBarIcon(36, false), menuBarIcon(36, true)
	if bytes.Equal(plain, dotted) {
		t.Fatal("the dot is missing")
	}
	alpha := func(b []byte, x, y int) uint32 {
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if w := img.Bounds().Dx(); w != 36 {
			t.Fatalf("%d px wide", w)
		}
		_, _, _, a := img.At(x, y).RGBA()
		return a >> 8
	}
	if a := alpha(dotted, 28, 8); a != 255 { // the dot's middle
		t.Errorf("dot alpha %d", a)
	}
	if a := alpha(dotted, 24, 13); a != 0 { // in the gap (part of the square in the plain icon)
		t.Errorf("gap alpha %d", a)
	}
	if a := alpha(plain, 24, 13); a != 255 {
		t.Errorf("plain icon at the gap: alpha %d", a)
	}
	if alpha(plain, 6, 30) != alpha(dotted, 6, 30) { // far from the dot
		t.Error("the rest of the icon changed")
	}
}
