//go:build !windows

package winsys

// asSecondCopy makes the next AcquireSingleInstance act as another copy of the program: this copy's lock stays held
// (the second copy opens the file again and runs into it), and the returned function gives it back.
func asSecondCopy() (back func()) {
	held := lockFile
	lockFile = nil
	return func() { lockFile = held }
}
