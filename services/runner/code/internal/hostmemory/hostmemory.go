// Package hostmemory reads what the machine says of its own memory: how much
// it has, and whether its kernel judges it critically short of it. The Runner
// admits managed commands by it (DECISIONS.md D17).
package hostmemory

import "errors"

// ErrUnsupported is returned on a platform this package cannot read.
var ErrUnsupported = errors.New("the machine's memory cannot be read on this platform")
