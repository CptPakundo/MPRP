//go:build windows

package winsys

import (
	"testing"
)

func TestWindowIdentity(t *testing.T) {
	const exe = `C:\Programs\Sample\MPRP.exe`
	id, name, command, icon := windowIdentity(exe, "")
	if id != "MPRP" || name != "MPRP" || command != `"`+exe+`"` || icon != exe+",0" {
		t.Errorf("the installed copy: id %q, name %q, command %q, icon %q", id, name, command, icon)
	}
	// a copy with a data folder of its own: another button group, and a pinned button starts it with that folder
	id2, name2, command2, _ := windowIdentity(exe, `D:\Portable\data\`)
	if id2 == id || id2 != "MPRP-91f0a588" {
		t.Errorf("a copy with its own folder has the ID %q (the installed one: %q)", id2, id)
	}
	if name2 != "MPRP" || command2 != `"`+exe+`" --home "D:\Portable\data"` {
		t.Errorf("a copy with its own folder: name %q, command %q", name2, command2)
	}
}
