//go:build !(darwin || freebsd || netbsd || openbsd || dragonfly)

package diagnostics

import "context"

// Watch does nothing here: these systems have no status-request signal that an
// older Runner would survive receiving.
func Watch(context.Context, string) {}
