//go:build windows

package winsys

// asSecondCopy makes the next AcquireSingleInstance act as another copy of the program: this copy's mutexes stay held
// (they are what the second copy runs into), and the returned function gives them back.
func asSecondCopy() (back func()) {
	held := instanceMutexes
	instanceMutexes = nil
	return func() { instanceMutexes = held }
}
