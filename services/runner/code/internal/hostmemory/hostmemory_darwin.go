package hostmemory

import "golang.org/x/sys/unix"

// Physical is the machine's physical memory, in bytes.
func Physical() (uint64, error) { return unix.SysctlUint64("hw.memsize") }

// The kernel's memory pressure levels (kern.memorystatus_vm_pressure_level):
// 1 normal, 2 warning, 4 critical.
const pressureCritical = 4

// Critical reports that the kernel is at its critical memory pressure level:
// it is compressing and swapping and has little left to reclaim.
func Critical() (bool, error) {
	level, err := unix.SysctlUint32("kern.memorystatus_vm_pressure_level")
	return level >= pressureCritical, err
}
