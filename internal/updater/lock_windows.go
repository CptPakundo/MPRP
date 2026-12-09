//go:build windows

package updater

import (
	"errors"
	"syscall"
)

// errSharingViolation is Windows' ERROR_SHARING_VIOLATION (32): another process has the file open without sharing
// delete or rename access. The standard library names ERROR_ACCESS_DENIED but not this one.
const errSharingViolation syscall.Errno = 32

// isLockError reports whether err is the kind of refusal that passes by itself: a file another process (typically
// Windows' own scan of a program that has just started or a file just written) holds for a moment. A rename or removal
// then fails with a sharing violation, or with access denied.
func isLockError(err error) bool {
	return errors.Is(err, errSharingViolation) || errors.Is(err, syscall.ERROR_ACCESS_DENIED)
}
