package updater

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var errTestLocked = errors.New("locked for a moment")

// lockedRenames replaces the file operations: the first n renames fail with a lock (every one when n < 0), and the
// calls are counted. Restored when the test ends; sleeping is skipped.
func lockedRenames(t *testing.T, n int) *int {
	t.Helper()
	oldRename, oldTransient, oldPause := renameFile, isTransient, pause
	t.Cleanup(func() { renameFile, isTransient, pause = oldRename, oldTransient, oldPause })
	calls := 0
	renameFile = func(from, to string) error {
		calls++
		if n < 0 || calls <= n {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: errTestLocked}
		}
		return os.Rename(from, to)
	}
	isTransient = func(err error) bool { return errors.Is(err, errTestLocked) }
	pause = func(time.Duration) {}
	return &calls
}

func twoFiles(t *testing.T) (exe, next string) {
	t.Helper()
	dir := t.TempDir()
	exe, next = filepath.Join(dir, "a.exe"), filepath.Join(dir, "a.exe.next")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(next, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe, next
}

func content(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		return "<" + err.Error() + ">"
	}
	return string(b)
}

func TestSwapRetriesALockedRename(t *testing.T) {
	exe, next := twoFiles(t)
	calls := lockedRenames(t, 2)
	if err := Swap(exe, next); err != nil {
		t.Fatal(err)
	}
	if *calls != 4 { // two refused, then the two renames
		t.Fatalf("rename calls = %d, want 4", *calls)
	}
	if got := content(t, exe); got != "new" {
		t.Fatalf("exe = %q, want the new program", got)
	}
	if got := content(t, exe+".old"); got != "old" {
		t.Fatalf("exe.old = %q, want the old program", got)
	}
}

func TestSwapGivesUpAfterLockTries(t *testing.T) {
	exe, next := twoFiles(t)
	calls := lockedRenames(t, -1)
	if err := Swap(exe, next); !errors.Is(err, errTestLocked) {
		t.Fatalf("err = %v, want the lock error", err)
	}
	if *calls != lockTries {
		t.Fatalf("rename calls = %d, want %d", *calls, lockTries)
	}
	if got := content(t, exe); got != "old" {
		t.Fatalf("exe = %q, must be as it was", got)
	}
	if got := content(t, next); got != "new" {
		t.Fatalf("next = %q, must be untouched", got)
	}
}

func TestSwapDoesNotRetryOtherErrors(t *testing.T) {
	dir := t.TempDir()
	exe, next := filepath.Join(dir, "missing.exe"), filepath.Join(dir, "next")
	calls := lockedRenames(t, 0) // real renames; a missing file is not a lock
	if err := Swap(exe, next); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want not exist", err)
	}
	if *calls != 1 {
		t.Fatalf("rename calls = %d, want 1", *calls)
	}
}

func TestSwapRollsBackWhenTheSecondRenameStaysLocked(t *testing.T) {
	exe, next := twoFiles(t)
	oldRename, oldTransient, oldPause := renameFile, isTransient, pause
	t.Cleanup(func() { renameFile, isTransient, pause = oldRename, oldTransient, oldPause })
	renameFile = func(from, to string) error {
		if from == next {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: errTestLocked}
		}
		return os.Rename(from, to)
	}
	isTransient = func(err error) bool { return errors.Is(err, errTestLocked) }
	pause = func(time.Duration) {}
	if err := Swap(exe, next); !errors.Is(err, errTestLocked) {
		t.Fatalf("err = %v, want the lock error", err)
	}
	if got := content(t, exe); got != "old" {
		t.Fatalf("exe = %q, the old program must be put back", got)
	}
}

func TestRestoreRetriesAndGivesUp(t *testing.T) {
	exe, next := twoFiles(t)
	if err := Swap(exe, next); err != nil {
		t.Fatal(err)
	}
	calls := lockedRenames(t, 2)
	if err := Restore(exe); err != nil {
		t.Fatal(err)
	}
	if *calls != 4 {
		t.Fatalf("rename calls = %d, want 4", *calls)
	}
	if content(t, exe) != "old" || content(t, exe+".new") != "new" {
		t.Fatal("the old program must be back and the new one set aside")
	}

	exe, next = twoFiles(t)
	if err := Swap(exe, next); err != nil {
		t.Fatal(err)
	}
	calls = lockedRenames(t, -1)
	if err := Restore(exe); !errors.Is(err, errTestLocked) {
		t.Fatalf("err = %v, want the lock error", err)
	}
	if *calls != lockTries {
		t.Fatalf("rename calls = %d, want %d", *calls, lockTries)
	}
	if got := content(t, exe); got != "new" {
		t.Fatalf("exe = %q, the new program stays in place", got)
	}
}

func TestRestoreDoesNotRetryOtherErrors(t *testing.T) {
	exe, next := twoFiles(t)
	if err := Swap(exe, next); err != nil {
		t.Fatal(err)
	}
	os.Remove(exe) // the program file is gone: a rename reports not found
	calls := lockedRenames(t, 0)
	if err := Restore(exe); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want not exist", err)
	}
	if *calls != 1 {
		t.Fatalf("rename calls = %d, want 1", *calls)
	}
}
