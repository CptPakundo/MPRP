//go:build !windows

package updater

// isLockError is always false here: a rename or removal is never refused because another process holds the file.
func isLockError(error) bool { return false }
