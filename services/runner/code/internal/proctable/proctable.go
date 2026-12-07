// Package proctable reads what the process table says about other processes
// of this user: the members of a process group, a process's executable, and
// its environment. It never signals; procid identifies a process before
// anything does.
package proctable

import (
	"bytes"
	"errors"
)

// ErrUnsupported: this system does not say.
var ErrUnsupported = errors.New("the process table cannot be read on this system")

// Group is the PIDs of every process in process group pgid.
func Group(pgid int) ([]int, error) { return group(pgid) }

// Load is the machine's load average over 1, 5 and 15 minutes: how many
// processes wanted a core, on average.
func Load() ([3]float64, error) { return load() }

// Process is one process of the table: its parent and its process group.
type Process struct{ PID, PPID, PGID int }

// All is every process the table lists, with its parent and group.
func All() ([]Process, error) { return all() }

// Args is process pid's arguments, the program's name first.
func Args(pid int) ([]string, error) { return args(pid) }

// Parent is process pid's parent PID.
func Parent(pid int) (int, error) { return parent(pid) }

// Executable is the path of the program process pid runs.
func Executable(pid int) (string, error) { return executable(pid) }

// Environ is process pid's environment as it started ("NAME=value"). The
// system lets a user read only their own processes'.
func Environ(pid int) ([]string, error) { return environ(pid) }

// splitNull splits NUL-terminated strings, skipping empty ones.
func splitNull(data []byte) []string {
	var out []string
	for _, field := range bytes.Split(data, []byte{0}) {
		if len(field) > 0 {
			out = append(out, string(field))
		}
	}
	return out
}
