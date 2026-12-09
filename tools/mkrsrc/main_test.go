package main

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/hex"
	"os"
	"testing"
)

func TestBuildProducesValidObject(t *testing.T) {
	ico, err := os.ReadFile("../../internal/assets/icon.ico")
	if err != nil {
		t.Fatal(err)
	}
	obj, err := Build(ico, "3.0.0")
	if err != nil {
		t.Fatal(err)
	}
	f, err := pe.NewFile(bytes.NewReader(obj))
	if err != nil {
		t.Fatal(err)
	}
	if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || len(f.Sections) != 1 || f.Sections[0].Name != ".rsrc" {
		t.Fatalf("unexpected object: machine %x, %d sections", f.Machine, len(f.Sections))
	}
	// 6 icon images + the icon group + the version block + the manifest, each with one relocation
	if f.Sections[0].NumberOfRelocations != 9 {
		t.Fatalf("relocations: %d", f.Sections[0].NumberOfRelocations)
	}
	if _, err := Build(ico, "x"); err == nil {
		t.Fatal("bad version should be rejected")
	}
	if _, err := Build([]byte("nope"), "1.0.0"); err == nil {
		t.Fatal("bad icon should be rejected")
	}
}

// TestBuildBytes pins the object's exact bytes for a tiny icon file with two images (5 and 8 bytes, so the first
// is padded): the hash was taken from the code before the object was split into named steps.
func TestBuildBytes(t *testing.T) {
	ico := []byte{0, 0, 1, 0, 2, 0}
	for _, e := range []struct{ size, off byte }{{5, 38}, {8, 43}} {
		ico = append(ico, 16, 16, 0, 0, 1, 0, 32, 0, e.size, 0, 0, 0, e.off, 0, 0, 0)
	}
	ico = append(ico, "ABCDEFGHIJKLM"...)
	obj, err := Build(ico, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(obj)
	if got := hex.EncodeToString(sum[:]); got != "515a4592db2c8d105b116edee66184c1c496088ffc5af007b2e124a4d2deada3" {
		t.Fatalf("object bytes changed: %d bytes, sha256 %s", len(obj), got)
	}
}

// The exe description is built from the player table and reads as it did when it was written by hand (TestBuildBytes
// pins it inside the object too).
func TestFileDescription(t *testing.T) {
	const want = "MPRP - Media Player Rich Presence: Discord status for MPC-HC, MPC-BE, MPC-QT, mpv, VLC, PotPlayer, IINA, Kodi, Plex, Stremio, Jellyfin and Emby"
	if got := fileDescription(); got != want {
		t.Fatalf("%q\nwant %q", got, want)
	}
}
