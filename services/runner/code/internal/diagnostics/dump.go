// Package diagnostics lets a person see what a running Runner is doing
// without stopping it. A Runner that answers slowly is usually waiting, not
// computing, and a CPU sample of it shows nothing: what it waits on is in its
// goroutine stacks.
package diagnostics

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/pprof"
	"sort"
	"strings"
	"time"
)

// kept bounds the dumps a directory holds; the oldest go first.
const kept = 10

// Dump writes every goroutine's stack, with what each waits on and for how
// long, to a new owner-only file in dir, and returns its path. The Runner
// keeps running; nothing an agent holds is touched.
func Dump(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, fmt.Sprintf("goroutines-%s.txt", time.Now().UTC().Format("20060102T150405.000000000Z")))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	err = pprof.Lookup("goroutine").WriteTo(f, 2)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return "", err
	}
	prune(dir)
	return path, nil
}

func prune(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var dumps []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "goroutines-") && strings.HasSuffix(e.Name(), ".txt") {
			dumps = append(dumps, e.Name())
		}
	}
	sort.Strings(dumps) // The names sort by time.
	for len(dumps) > kept {
		_ = os.Remove(filepath.Join(dir, dumps[0]))
		dumps = dumps[1:]
	}
}
