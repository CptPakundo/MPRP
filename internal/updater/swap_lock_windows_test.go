//go:build windows

package updater

import (
	"errors"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestIsLockErrorOnWindows(t *testing.T) {
	for _, err := range []error{errSharingViolation, syscall.ERROR_ACCESS_DENIED,
		&os.LinkError{Op: "rename", Err: errSharingViolation}} {
		if !isLockError(err) {
			t.Errorf("%v must count as a lock", err)
		}
	}
	for _, err := range []error{syscall.ERROR_FILE_NOT_FOUND, syscall.ERROR_ALREADY_EXISTS, errors.New("other")} {
		if isLockError(err) {
			t.Errorf("%v must not count as a lock", err)
		}
	}
}

// A real lock: the program file is open without delete sharing for a moment, as a scan of it would hold it.
func TestSwapWaitsForARealLock(t *testing.T) {
	exe, next := twoFiles(t)
	name, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil,
		syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	released := make(chan struct{})
	go func() {
		defer close(released)
		time.Sleep(3 * lockWait / 2)
		syscall.CloseHandle(h)
	}()
	if err := Swap(exe, next); err != nil {
		<-released
		t.Fatal(err)
	}
	<-released
	if content(t, exe) != "new" || content(t, exe+".old") != "old" {
		t.Fatal("the files must end up swapped")
	}
}
