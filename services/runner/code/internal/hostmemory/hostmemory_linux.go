package hostmemory

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// meminfo reads the named fields of /proc/meminfo, in bytes.
func meminfo(names ...string) (map[string]uint64, error) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]uint64{}
	for scanner := bufio.NewScanner(f); scanner.Scan(); {
		name, rest, ok := strings.Cut(scanner.Text(), ":")
		fields := strings.Fields(rest)
		if !ok || len(fields) == 0 {
			continue
		}
		for _, wanted := range names {
			if name == wanted {
				kib, err := strconv.ParseUint(fields[0], 10, 64)
				if err != nil {
					return nil, err
				}
				out[name] = kib << 10
			}
		}
	}
	for _, wanted := range names {
		if _, ok := out[wanted]; !ok {
			return nil, fmt.Errorf("/proc/meminfo has no %s", wanted)
		}
	}
	return out, nil
}

// Physical is the machine's physical memory, in bytes.
func Physical() (uint64, error) {
	info, err := meminfo("MemTotal")
	return info["MemTotal"], err
}

// criticalShare: the kernel's estimate of the memory available to new work
// (MemAvailable) below one part in this many of the machine's is critical.
const criticalShare = 20

// Critical reports that the memory the kernel estimates is available to new
// work without swapping is under a twentieth of the machine's.
func Critical() (bool, error) {
	info, err := meminfo("MemTotal", "MemAvailable")
	if err != nil {
		return false, err
	}
	return info["MemAvailable"] < info["MemTotal"]/criticalShare, nil
}
