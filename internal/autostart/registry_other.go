//go:build !windows

package autostart

// registryRunValue is the Windows registry read (registry_windows.go); there is no registry elsewhere.
func registryRunValue(string) (string, bool) { return "", false }

// registryStartupApproved is the read of Windows' own startup switch (registry_windows.go); not needed elsewhere.
func registryStartupApproved(string) ([]byte, bool) { return nil, false }
