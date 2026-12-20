//go:build !darwin

package codex

import "os"

// A hard link survives removal of the versioned installation directory.
func cloneExecutable(src, dst string) error {
	return os.Link(src, dst)
}
