package diskcleanup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/unix"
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

func inventory(home, platform string) []Candidate {
	xdg := ".cache"
	relative := func(name string) string {
		value := os.Getenv(name)
		if filepath.IsAbs(value) {
			if rel, err := filepath.Rel(home, value); err == nil && rel != "." && filepath.IsLocal(rel) {
				return rel
			}
		}
		return ""
	}
	if dir := relative("XDG_CACHE_HOME"); dir != "" {
		xdg = dir
	}
	base, yarn, compiler := xdg, "yarn/v6", "sccache"
	if platform == "darwin" {
		base, yarn, compiler = "Library/Caches", "Yarn/v6", "Mozilla.sccache"
	}
	var out []Candidate
	add := func(key, path, label, note string) {
		out = append(out, Candidate{Key: key, Path: filepath.Join(home, path), Label: label, Note: note, Frees: "disk"})
	}
	cache := func(key, leaf, label, note string) {
		path := filepath.Join(base, leaf)
		variable := map[string]string{"go-build": "GOCACHE", "sccache": "SCCACHE_DIR"}[key]
		if variable != "" && os.Getenv(variable) != "" {
			path = relative(variable)
			if !(strings.HasPrefix(path, base+"/") || strings.HasPrefix(path, xdg+"/")) || (filepath.Base(path) != key && filepath.Base(path) != leaf) {
				return
			}
		}
		add(key, path, label, note)
	}
	cache("go-build", "go-build", "Go build cache", "Go recompiles packages on the next build.")
	cache("golangci-lint", "golangci-lint", "golangci-lint", "The next lint run repeats analysis.")
	cache("gopls", "gopls", "Go language server", "Your editor rebuilds its index.")
	cache("goimports", "goimports", "Go imports", "Import suggestions may be slower temporarily.")
	cache("staticcheck", "staticcheck", "Staticcheck", "Checks repeat package analysis.")
	cache("sccache", compiler, "Compiler cache", "Future builds may compile more files.")
	cache("node-gyp", "node-gyp", "Node headers", "Native modules may download headers again.")
	cache("yarn/v6", yarn, "Yarn package cache", "Offline installs may fail until packages download again.")
	cache("pip/http-v2", "pip/http-v2", "pip downloads", "Future installs may download packages again.")
	cache("pip/wheels", "pip/wheels", "pip wheels", "Some packages may need rebuilding.")
	cache("brew-downloads", "Homebrew/downloads", "Homebrew downloads", "Homebrew downloads bottles again when needed.")
	add("npm", ".npm/_cacache", "npm downloads", "Offline installs may fail until packages download again.")
	add("npx", ".npm/_npx", "npx tools", "npx reinstalls tools on demand.")
	add("cargo-src", ".cargo/registry/src", "Cargo registry sources", "Cargo extracts crates again on the next build.")
	add("cargo-cache", ".cargo/registry/cache", "Cargo downloads", "Offline builds may fail until crates download again.")
	add("cargo-checkouts", ".cargo/git/checkouts", "Cargo Git checkouts", "Local edits in these checkouts will be lost.")
	add("cargo-db", ".cargo/git/db", "Cargo Git repositories", "Cargo downloads Git dependencies again.")
	add("uv", filepath.Join(xdg, "uv"), "uv cache", "Future installs may need network access.")
	if platform == "darwin" {
		add("derived-data", "Library/Developer/Xcode/DerivedData", "Xcode DerivedData", "Xcode rebuilds projects and indexes.")
	}
	return out
}

func Pressure(free, total int64) string {
	ratio := float64(free) / float64(total)
	if ratio < 0.05 {
		return "critical"
	}
	if ratio < 0.15 {
		return "tight"
	}
	return "normal"
}

func volume(home string) (Scan, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(home, &stat); err != nil {
		return Scan{}, err
	}
	s := Scan{DryRun: true}
	s.Disk.Free = int64(stat.Bavail) * int64(stat.Bsize)
	s.Disk.Total = int64(stat.Blocks) * int64(stat.Bsize)
	s.Pressure = Pressure(s.Disk.Free, s.Disk.Total)
	return s, nil
}

func Measure(ctx context.Context) Result {
	home, err := os.UserHomeDir()
	if err != nil {
		return Result{Error: err.Error()}
	}
	s, err := volume(home)
	if err != nil {
		return Result{Error: err.Error()}
	}
	for _, c := range inventory(home, runtime.GOOS) {
		if ctx.Err() != nil {
			return Result{Error: ctx.Err().Error()}
		}
		dir, st, err := openDirectory(home, c.Path, true)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			s.Warnings = append(s.Warnings, c.Label+" · "+err.Error())
			continue
		}
		c.Revision = revision(st)
		bounded, cancel := context.WithTimeout(ctx, 90*time.Second)
		size, err := walk(bounded, dir, st, false)
		cancel()
		dir.Close()
		if err != nil {
			c.Issue = err.Error()
			s.Warnings = append(s.Warnings, c.Label+" · "+c.Issue)
		} else {
			c.Bytes = &size
		}
		s.Targets = append(s.Targets, c)
	}
	sort.SliceStable(s.Targets, func(i, j int) bool {
		a, b := s.Targets[i].Bytes, s.Targets[j].Bytes
		return a != nil && (b == nil || *a > *b)
	})
	return Result{Scan: s, At: time.Now().UTC()}
}

func Clear(ctx context.Context, items []Candidate, threshold uint32) (string, error) {
	if len(items) == 0 {
		return "", errors.New("choose a cache first")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	allowed := map[string]string{}
	for _, c := range inventory(home, runtime.GOOS) {
		allowed[c.Key] = c.Path
	}
	for _, item := range items {
		if item.Path == "" || item.Path != allowed[item.Key] || item.Revision == "" {
			return "", errors.New("unknown cache selection")
		}
		delete(allowed, item.Key)
	}
	before, err := volume(home)
	if err != nil {
		return "", err
	}
	current := before
	cleared := 0
	var failures []error
	for _, item := range items {
		if ctx.Err() != nil {
			failures = append(failures, ctx.Err())
			break
		}
		if current.Disk.Free >= int64(threshold)<<30 && threshold != 0 {
			break
		}
		dir, st, err := openDirectory(home, item.Path, true)
		if err == nil {
			if revision(st) != item.Revision {
				err = errors.New("cache changed since review, scan again")
			} else {
				_, err = walk(ctx, dir, st, true)
			}
			dir.Close()
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s — %w", item.Label, err))
		} else {
			cleared++
		}
		interrupted := err != nil && ctx.Err() != nil
		current, err = volume(home)
		if err != nil {
			return fmt.Sprintf("Cleared %d of %d selected · Free space unavailable · %v", cleared, len(items), err), errors.Join(append(failures, err)...)
		}
		if interrupted {
			break
		}
	}
	message := fmt.Sprintf("Cleared %d of %d selected · %+.2f GiB net free space", cleared, len(items), float64(current.Disk.Free-before.Disk.Free)/(1<<30))
	for _, failure := range failures {
		message += " · " + failure.Error()
	}
	return message, errors.Join(failures...)
}
