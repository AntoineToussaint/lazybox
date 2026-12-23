package diskcleanup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const program = "dev-cleaner-ts"

func Available() bool {
	_, err := exec.LookPath(program)
	return err == nil
}

func Measure(ctx context.Context) Result { return scanProgram(ctx, program) }

// Only opaque inventory keys and identities from a Runner scan cross stdin.
// The executable independently checks them against a fresh inventory.
func Clear(ctx context.Context, items []Candidate, threshold uint32) (string, error) {
	type selection struct {
		Key      string `json:"key"`
		Revision string `json:"revision"`
	}
	var keys []selection
	for _, item := range items {
		if item.Key == "" || item.Revision == "" {
			return "", errors.New("missing cache identity")
		}
		keys = append(keys, selection{item.Key, item.Revision})
	}
	if len(keys) == 0 {
		return "", errors.New("choose a cache first")
	}
	data, err := json.Marshal(keys)
	if err != nil {
		return "", err
	}
	args := []string{"--clear-reviewed", "--yes", "--json"}
	if threshold > 0 {
		args = append(args, "--below-free-gib", strconv.Itoa(int(threshold)))
	}
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir, err = os.UserHomeDir()
	if err != nil {
		return "", err
	}
	cmd.Stdin = bytes.NewReader(data)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.Output()
	var report struct {
		Skipped string `json:"skipped_reason"`
		Result  *struct {
			Cleaned, Incomplete int
			Change              int64 `json:"free_change_bytes"`
		}
		Targets []struct{ Status, Label, Detail string }
	}
	if json.Unmarshal(out, &report) != nil || report.Result == nil {
		if err == nil && report.Skipped == "enough_free_space" {
			return "Nothing to clear.", nil
		}
		return "", errors.New("Cleanup stopped. A cache may have changed. Scan again before retrying.")
	}
	message := fmt.Sprintf("Cleared %d of %d selected · %+.2f GiB net free space", report.Result.Cleaned, len(items), float64(report.Result.Change)/(1<<30))
	for _, t := range report.Targets {
		if t.Status == "incomplete" {
			message += " · " + t.Label + " — " + t.Detail
		}
	}
	return message, err
}

// Explore only descends into physical directories on the home volume. Its
// results have no keys and cannot be submitted as cleanup candidates.
func Explore(ctx context.Context, home, dir string) ([]Candidate, error) {
	root, err := filepath.EvalSymlinks(home)
	if err != nil {
		return nil, err
	}
	if dir != "" && (!filepath.IsLocal(dir) || filepath.Clean(dir) != dir) {
		return nil, errors.New("invalid directory")
	}
	path := filepath.Join(root, dir)
	if resolved, err := filepath.EvalSymlinks(path); err != nil || resolved != path {
		return nil, errors.New("linked or unavailable directory")
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return nil, errors.New("directory unavailable")
	}
	rootInfo, err := os.Stat(root)
	if err != nil || rootInfo.Sys().(*syscall.Stat_t).Dev != info.Sys().(*syscall.Stat_t).Dev {
		return nil, errors.New("outside the home volume")
	}
	cmd := exec.CommandContext(ctx, "du", "-x", "-k", "-d", "1", path)
	cmd.WaitDelay = 3 * time.Second
	data, runErr := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var rows []Candidate
	for _, line := range strings.Split(string(data), "\n") {
		n, p, ok := strings.Cut(line, "\t")
		if !ok || filepath.Dir(p) != path || p == path {
			continue
		}
		kb, err := strconv.ParseInt(n, 10, 64)
		if err != nil || kb < 0 {
			continue
		}
		size := kb * 1024
		rows = append(rows, Candidate{Label: filepath.Base(p), Path: filepath.Join(dir, filepath.Base(p)), Bytes: &size})
	}
	sort.Slice(rows, func(i, j int) bool { return *rows[i].Bytes > *rows[j].Bytes })
	if len(rows) > 200 {
		rows = rows[:200]
	}
	if runErr != nil {
		return rows, errors.New("Some folders could not be measured. Sizes may be low.")
	}
	return rows, nil
}
