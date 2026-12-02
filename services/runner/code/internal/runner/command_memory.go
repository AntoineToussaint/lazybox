package runner

import (
	"context"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/hostmemory"
)

// systemMemory is the machine's own memory, as commands.MemoryProbe: what the
// kernel says of its pressure, and the resident memory of process trees as
// the process inventory measures them (sampleProcesses).
type systemMemory struct{}

func (systemMemory) Critical() (bool, error) { return hostmemory.Critical() }

func (systemMemory) Resident(pids []int) (map[int]uint64, error) {
	var roots []int
	for _, pid := range pids {
		if pid > 0 {
			roots = append(roots, pid)
		}
	}
	samples, err := sampleProcesses(context.Background(), roots)
	if err != nil {
		return nil, err
	}
	out := make(map[int]uint64, len(samples))
	for pid, sample := range samples {
		out[pid] = sample.memory
	}
	return out, nil
}

// commandMemoryBudget is the memory the Runner's managed commands may hold
// between them: what was configured, or else half of the machine's physical
// memory, which leaves the other half to the agents, the editor and the
// system. Zero (the machine's memory cannot be read) leaves only the
// machine's own pressure to hold a command back.
func commandMemoryBudget(configured int64) uint64 {
	if configured > 0 {
		return uint64(configured)
	}
	physical, err := hostmemory.Physical()
	if err != nil {
		return 0
	}
	return physical / 2
}
