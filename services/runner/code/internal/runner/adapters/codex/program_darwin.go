package codex

import "golang.org/x/sys/unix"

// Share storage for large binaries while isolating the session from updates.
func cloneExecutable(src, dst string) error {
	return unix.Clonefile(src, dst, 0)
}
