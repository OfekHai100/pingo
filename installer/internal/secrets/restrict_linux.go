//go:build !windows

package secrets

import "os"

// On POSIX, os.WriteFile's mode argument already enforces owner-only access
// via the real filesystem permission bits, so there is nothing further to do
// beyond what secrets.go's os.MkdirAll(0o700)/os.WriteFile(0o600) already did.

func restrictDir(path string) error {
	return os.Chmod(path, 0o700)
}

func restrictFile(path string) error {
	return os.Chmod(path, 0o600)
}
