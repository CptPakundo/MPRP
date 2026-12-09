// mkrsrc writes a Windows resource object (.syso) holding the program's icon, version information and application manifest (per-monitor DPI awareness), so the
// finished MPRP.exe has an icon in Explorer and proper details in Task Manager. The Go linker picks the
// .syso up automatically when it sits next to the main package. Standard library only.
//
//	go run ./tools/mkrsrc -icon internal/assets/icon.ico -version X.Y.Z -out cmd/mprp/rsrc_windows_amd64.syso
package main

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/CptPakundo/MPRP/internal/core"
)

var le = binary.LittleEndian

// fileDescription is the exe's description: the players of the player table that are named one by one (not those read
// only through MPRIS), in its order.
func fileDescription() string {
	var names []string
	for _, p := range core.Players() {
		if !p.MPRISOnly {
			names = append(names, p.Name)
		}
	}
	last := len(names) - 1
	return "MPRP - Media Player Rich Presence: Discord status for " + strings.Join(names[:last], ", ") + " and " + names[last]
}

func main() {
	icon := flag.String("icon", "internal/assets/icon.ico", "icon file")
	version := flag.String("version", "0.0.0", "version, e.g. 1.2.3")
	out := flag.String("out", "rsrc_windows_amd64.syso", "output object file")
	flag.Parse()
	ico, err := os.ReadFile(*icon)
	if err != nil {
		fatal(err)
	}
	obj, err := Build(ico, *version)
	if err != nil {
		fatal(err)
	}
	if err := os.WriteFile(*out, obj, 0o644); err != nil {
		fatal(err)
	}
}

func fatal(err error) { fmt.Fprintln(os.Stderr, "mkrsrc:", err); os.Exit(1) }

// langEnglishUS is the language id of every resource.
const langEnglishUS = 0x0409

// The .ico file: a 6-byte header (reserved, type, image count) and 16-byte directory entries.
const (
	icoHeaderSize    = 6
	icoDirEntrySize  = 16
	icoTypeIcon      = 1
	icoEntryInfoSize = 8 // width, height, colors, reserved, planes, bit count
	icoEntrySizeAt   = 8
	icoEntryOffsetAt = 12
)

// Resource type ids.
const (
	rtIcon      = 3
	rtGroupIcon = 14
	rtVersion   = 16
	rtManifest  = 24
)

type leaf struct {
	typ, name, lang uint32
	data            []byte
}

// Build makes the COFF object for an .ico file and a version string.
func Build(ico []byte, version string) ([]byte, error) {
	if len(ico) < icoHeaderSize || le.Uint16(ico[0:]) != 0 || le.Uint16(ico[2:]) != icoTypeIcon {
		return nil, fmt.Errorf("not an .ico file")
	}
	n := int(le.Uint16(ico[4:]))
	if n == 0 || len(ico) < icoHeaderSize+icoDirEntrySize*n {
		return nil, fmt.Errorf("bad .ico directory")
	}
	var leaves []leaf
	group := new(bytes.Buffer)
	binary.Write(group, le, [3]uint16{0, icoTypeIcon, uint16(n)})
	for i := 0; i < n; i++ {
		e := ico[icoHeaderSize+icoDirEntrySize*i:]
		size, off := le.Uint32(e[icoEntrySizeAt:]), le.Uint32(e[icoEntryOffsetAt:])
		if int(off)+int(size) > len(ico) {
			return nil, fmt.Errorf("icon image %d is cut off", i)
		}
		id := uint16(i + 1)
		leaves = append(leaves, leaf{rtIcon, uint32(id), langEnglishUS, ico[off : off+size]})
		group.Write(e[0:icoEntryInfoSize]) // width, height, colors, reserved, planes, bit count
		binary.Write(group, le, size)
		binary.Write(group, le, id)
	}
	leaves = append(leaves, leaf{rtGroupIcon, 1, langEnglishUS, group.Bytes()})
	vi, err := versionInfo(version)
	if err != nil {
		return nil, err
	}
	leaves = append(leaves, leaf{rtVersion, 1, langEnglishUS, vi})
	leaves = append(leaves, leaf{rtManifest, 1, langEnglishUS, []byte(manifest)})
	return coff(leaves), nil
}

// manifest makes the process DPI-aware: without it Windows scales the tray icon and menu as bitmaps on high-DPI screens.
const manifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2,PerMonitor</dpiAwareness>
    </windowsSettings>
  </application>
</assembly>
`

func pad4(b *bytes.Buffer) {
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
}

// ---- resource tree -----------------------------------------------------------------

// Sizes of the records of a resource directory tree (PE format, "The .rsrc Section").
const (
	resDirHeaderSize = 16 // IMAGE_RESOURCE_DIRECTORY
	resDirEntrySize  = 8  // IMAGE_RESOURCE_DIRECTORY_ENTRY
	resDataEntrySize = 16 // IMAGE_RESOURCE_DATA_ENTRY
	// resSubdirFlag, set in an entry's offset, marks that it points to another directory, not a data entry.
	resSubdirFlag = 0x80000000
	// resIDEntriesShift: the number of entries with an id is the high half of the directory header's last dword.
	resIDEntriesShift = 16
)

// resTree is the resource tree's layout: the leaves grouped by type, and the offset of every directory, data entry
// and data in the section.
type resTree struct {
	types      []uint32
	byType     map[uint32][]leaf
	typeDirOff map[uint32]int
	nameDirOff map[[2]uint32]int
	entryOff   map[[2]uint32]int
	dataOff    map[[2]uint32]int
}

// groupLeaves groups the leaves by type, the types in ascending order.
func groupLeaves(leaves []leaf) *resTree {
	t := &resTree{byType: map[uint32][]leaf{}}
	for _, l := range leaves {
		if _, ok := t.byType[l.typ]; !ok {
			t.types = append(t.types, l.typ)
		}
		t.byType[l.typ] = append(t.byType[l.typ], l)
	}
	slices.Sort(t.types)
	return t
}

// layout places: root dir | per-type dirs | per-name dirs | data entries | data.
func (t *resTree) layout() {
	rootSize := resDirHeaderSize + resDirEntrySize*len(t.types)
	off := rootSize
	t.typeDirOff = map[uint32]int{}
	for _, ty := range t.types {
		t.typeDirOff[ty] = off
		off += resDirHeaderSize + resDirEntrySize*len(t.byType[ty])
	}
	t.nameDirOff = map[[2]uint32]int{}
	for _, ty := range t.types {
		for _, l := range t.byType[ty] {
			t.nameDirOff[[2]uint32{ty, l.name}] = off
			off += resDirHeaderSize + resDirEntrySize // one language per name
		}
	}
	t.entryOff = map[[2]uint32]int{}
	for _, ty := range t.types {
		for _, l := range t.byType[ty] {
			t.entryOff[[2]uint32{ty, l.name}] = off
			off += resDataEntrySize
		}
	}
	t.dataOff = map[[2]uint32]int{}
	cur := off
	for _, ty := range t.types {
		for _, l := range t.byType[ty] {
			t.dataOff[[2]uint32{ty, l.name}] = cur
			cur += (len(l.data) + 3) &^ 3
		}
	}
}

// section writes the resource section's bytes and returns them with the position of every data entry's address
// field, which the object file's relocations point at.
func (t *resTree) section() (raw *bytes.Buffer, relocAt []uint32) {
	raw = new(bytes.Buffer)
	dir := func(ids int) { // id entries in the high half of the last dword
		binary.Write(raw, le, [4]uint32{0, 0, 0, uint32(ids) << resIDEntriesShift})
	}
	dir(len(t.types))
	for _, ty := range t.types {
		binary.Write(raw, le, [2]uint32{ty, resSubdirFlag | uint32(t.typeDirOff[ty])})
	}
	for _, ty := range t.types {
		dir(len(t.byType[ty]))
		ls := t.byType[ty]
		slices.SortStableFunc(ls, func(a, b leaf) int { return cmp.Compare(a.name, b.name) })
		for _, l := range ls {
			binary.Write(raw, le, [2]uint32{l.name, resSubdirFlag | uint32(t.nameDirOff[[2]uint32{ty, l.name}])})
		}
	}
	for _, ty := range t.types {
		for _, l := range t.byType[ty] {
			dir(1)
			binary.Write(raw, le, [2]uint32{l.lang, uint32(t.entryOff[[2]uint32{ty, l.name}])})
		}
	}
	for _, ty := range t.types {
		for _, l := range t.byType[ty] {
			relocAt = append(relocAt, uint32(raw.Len()))
			binary.Write(raw, le, [4]uint32{uint32(t.dataOff[[2]uint32{ty, l.name}]), uint32(len(l.data)), 0, 0}) // RVA fixed by relocation
		}
	}
	for _, ty := range t.types {
		for _, l := range t.byType[ty] {
			raw.Write(l.data)
			pad4(raw)
		}
	}
	return raw, relocAt
}

// ---- COFF object file --------------------------------------------------------------

// Numbers of the COFF object file format (PE format, "COFF File Header", "Section Table", "COFF Relocations",
// "COFF Symbol Table").
const (
	coffFileHeaderSize    = 20 // IMAGE_FILE_HEADER
	coffSectionHeaderSize = 40 // IMAGE_SECTION_HEADER
	coffRelocationSize    = 10 // IMAGE_RELOCATION
	coffSectionNameSize   = 8
	coffSymbolCount       = 2 // the section symbol and its auxiliary record
	coffEmptyStringTable  = 4 // the string table's size field counts itself

	imageFileMachineAMD64 = 0x8664

	// The .rsrc section: initialized data, readable and writable.
	imageScnCntInitializedData = 0x00000040
	imageScnMemRead            = 0x40000000
	imageScnMemWrite           = 0x80000000
	rsrcSectionCharacteristics = imageScnCntInitializedData | imageScnMemRead | imageScnMemWrite

	imageRelAMD64Addr32NB = 3 // 32-bit address without image base
	imageSymClassStatic   = 3
	rsrcSectionNumber     = 1 // sections are numbered from 1
)

// coff writes the object file around the resource section: file header, section header, the section's bytes,
// relocations, symbols and string table.
func coff(leaves []leaf) []byte {
	tree := groupLeaves(leaves)
	tree.layout()
	raw, relocAt := tree.section()
	return coffObject(raw, relocAt)
}

func coffObject(raw *bytes.Buffer, relocAt []uint32) []byte {
	rawOff := coffFileHeaderSize + coffSectionHeaderSize
	relOff := rawOff + raw.Len()
	symOff := relOff + coffRelocationSize*len(relocAt)
	out := new(bytes.Buffer)
	binary.Write(out, le, struct {
		Machine, Sections  uint16
		Time, SymPtr, Syms uint32
		OptSize, Chars     uint16
	}{imageFileMachineAMD64, 1, 0, uint32(symOff), coffSymbolCount, 0, 0})
	var name [coffSectionNameSize]byte
	copy(name[:], ".rsrc")
	out.Write(name[:])
	binary.Write(out, le, struct {
		VSize, VAddr, RawSize, RawPtr, RelPtr, LinePtr uint32
		Relocs, Lines                                  uint16
		Chars                                          uint32
	}{0, 0, uint32(raw.Len()), uint32(rawOff), uint32(relOff), 0, uint16(len(relocAt)), 0, rsrcSectionCharacteristics})
	out.Write(raw.Bytes())
	for _, at := range relocAt {
		binary.Write(out, le, struct {
			Addr, Sym uint32
			Type      uint16
		}{at, 0, imageRelAMD64Addr32NB}) // against the section symbol
	}
	// symbol 0: the section; symbol 1: its auxiliary record
	out.Write(name[:])
	binary.Write(out, le, struct {
		Value   uint32
		Section int16
		Type    uint16
		Class   uint8
		Aux     uint8
	}{0, rsrcSectionNumber, 0, imageSymClassStatic, 1})
	binary.Write(out, le, struct {
		Len           uint32
		Relocs, Lines uint16
		Check         uint32
		Number        uint16
		Selection     uint8
		Unused        [3]byte
	}{uint32(raw.Len()), uint16(len(relocAt)), 0, 0, 0, 0, [3]byte{}})
	binary.Write(out, le, uint32(coffEmptyStringTable))
	return out.Bytes()
}

// ---- VERSIONINFO -------------------------------------------------------------------

func u16z(s string) []byte {
	u := utf16.Encode([]rune(s))
	u = append(u, 0)
	b := make([]byte, 2*len(u))
	for i, c := range u {
		le.PutUint16(b[2*i:], c)
	}
	return b
}

// block writes one version-info structure: length, value length, type, key, padding, value, then children.
func block(key string, valueLen, typ uint16, value []byte, children ...[]byte) []byte {
	b := new(bytes.Buffer)
	b.Write([]byte{0, 0}) // length, patched below
	binary.Write(b, le, valueLen)
	binary.Write(b, le, typ)
	b.Write(u16z(key))
	pad4(b)
	b.Write(value)
	for _, c := range children {
		pad4(b)
		b.Write(c)
	}
	out := b.Bytes()
	le.PutUint16(out[0:], uint16(len(out)))
	return out
}

// VS_VERSIONINFO numbers (Win32 "VS_FIXEDFILEINFO" and "Version Information").
const (
	vsFixedFileInfoSignature = 0xFEEF04BD
	vsFixedFileInfoVersion   = 0x00010000
	vsFileFlagsMask          = 0x3F       // VS_FFI_FILEFLAGSMASK
	vosNT32                  = 0x00040004 // VOS_NT_WINDOWS32
	vftApp                   = 1          // VFT_APP
	vsFixedFileInfoSize      = 52         // 13 dwords
	vsTypeBinary             = 0          // wType of a block holding binary data (or nothing)
	vsTypeText               = 1          // wType of a block holding text (or only children)
	translationSize          = 4
	englishUSUnicodeLangCP   = 0x04B00409 // language 0x0409, code page 1200 (Unicode)
)

var reVer = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)`)

func versionInfo(version string) ([]byte, error) {
	m := reVer.FindStringSubmatch(version)
	if m == nil {
		return nil, fmt.Errorf("version %q must start with major.minor.patch", version)
	}
	var v [4]uint16
	for i := 0; i < 3; i++ {
		n, _ := strconv.Atoi(m[i+1])
		v[i] = uint16(n)
	}
	ms := uint32(v[0])<<16 | uint32(v[1])
	ls := uint32(v[2])<<16 | uint32(v[3])
	fixed := new(bytes.Buffer)
	binary.Write(fixed, le, [13]uint32{vsFixedFileInfoSignature, vsFixedFileInfoVersion, ms, ls, ms, ls, vsFileFlagsMask, 0, vosNT32, vftApp, 0, 0, 0})

	str := func(k, v string) []byte {
		val := u16z(v)
		return block(k, uint16(len(val)/2), vsTypeText, val)
	}
	var strs [][]byte
	for _, kv := range [][2]string{
		{"CompanyName", ""},
		{"Comments", "Made with AI (vibe coded). MIT License, no warranty."},
		{"FileDescription", fileDescription()},
		{"FileVersion", version},
		{"InternalName", "MPRP"},
		{"LegalCopyright", "MIT License"},
		{"OriginalFilename", "MPRP.exe"},
		{"ProductName", "MPRP"},
		{"ProductVersion", version},
	} {
		strs = append(strs, str(kv[0], kv[1]))
	}
	table := block("040904B0", 0, vsTypeText, nil, strs...)
	sfi := block("StringFileInfo", 0, vsTypeText, nil, table)
	tr := make([]byte, translationSize)
	le.PutUint32(tr, englishUSUnicodeLangCP)
	vfi := block("VarFileInfo", 0, vsTypeText, nil, block("Translation", translationSize, vsTypeBinary, tr))
	return block("VS_VERSION_INFO", vsFixedFileInfoSize, vsTypeBinary, fixed.Bytes(), sfi, vfi), nil
}
