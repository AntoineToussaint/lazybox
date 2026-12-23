package diskcleanup

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"sort"
	"time"
)

type Candidate struct {
	Label, Path, Frees, Note, Issue, Key, Revision string
	Bytes                                          *int64
}
type Scan struct {
	Pressure string `json:"disk_pressure"`
	DryRun   bool   `json:"dry_run"`
	Disk     struct {
		Free  int64 `json:"free_bytes"`
		Total int64 `json:"total_bytes"`
	}
	Targets  []Candidate
	Warnings []string
}

type Result struct {
	At    time.Time
	Scan  Scan
	Error string
}

func RunScan(ctx context.Context) Result {
	return scanProgram(ctx, "dev-cleaner")
}

func scanProgram(ctx context.Context, program string) Result {
	home, err := os.UserHomeDir()
	if err != nil {
		return Result{Error: "Could not resolve the Runner home directory."}
	}
	cmd := exec.CommandContext(ctx, program, "--dry-run", "--sizes", "--json")
	cmd.Dir = home
	cmd.WaitDelay = 5 * time.Second
	data, err := cmd.Output()
	if err != nil {
		return Result{Error: "Scan failed. Check that " + program + " is installed and runs on the Runner PATH."}
	}
	var s Scan
	if json.Unmarshal(data, &s) != nil || !s.DryRun || s.Disk.Total <= 0 {
		return Result{Error: "The cleaner returned an invalid disk report."}
	}
	rows := s.Targets[:0]
	for _, r := range s.Targets {
		if r.Frees == "disk" {
			rows = append(rows, r)
		}
	}
	s.Targets = rows
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].Bytes != nil && (rows[j].Bytes == nil || *rows[i].Bytes > *rows[j].Bytes)
	})
	return Result{Scan: s, At: time.Now().UTC()}
}

type Command struct {
	Title, Program string
	Args           []string
}

func Lookup(name string) (Command, bool) {
	switch name {
	case "disk-cleanup/go":
		return Command{"Clean Go caches", "dev-cleaner", []string{"--only", "go", "--caches-only", "--gentle", "--plain", "--verbose", "--yes"}}, true
	case "disk-cleanup/all":
		return Command{"Review cleanup targets", "dev-cleaner", []string{"--verbose", "--skip", "procs"}}, true
	}
	return Command{}, false
}
