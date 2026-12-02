//go:build !darwin && !linux

package hostmemory

// Physical is the machine's physical memory, in bytes.
func Physical() (uint64, error) { return 0, ErrUnsupported }

// Critical reports that the machine is critically short of memory.
func Critical() (bool, error) { return false, ErrUnsupported }
