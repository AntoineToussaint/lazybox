package accounts

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Subscriptions share what is the person's, not the account's.
//
// A subscription runs its provider in a private configuration directory so
// that accounts never share credentials (isolation.go). Claude Code and Codex
// also keep the person's own things there: auto-memory, skills, sub-agents,
// slash commands, user instructions. Left alone, each subscription learns and
// keeps its own: a memory written under one subscription is unknown to the
// next one, and a conversation that switches subscription at a limit forgets
// what the person taught it.
//
// Share moves those entries into one store beside the subscriptions and
// replaces each with a symbolic link to it, in every subscription of the
// provider. Claude's auto-memory is the exception: Claude Code refuses to read
// or write memory through a link, so each project's memory is merged into the
// store and the session is pointed at it with the autoMemoryDirectory setting
// (MemoryDirectory). Credentials, account metadata (.claude.json, auth.json), settings,
// transcripts, caches and databases stay in each subscription. An entry the
// provider syncs from the account (Claude's skills/synced) and an entry the
// person already linked elsewhere are left as they are.
//
// When two subscriptions hold different versions of one entry, the newer one
// is kept; the other is moved under backups/, never deleted. Two versions of
// one project's memory are merged file by file, and their MEMORY.md indexes
// line by line.

// Entry kinds.
const (
	sharedFile   = "file"
	sharedChild  = "child" // a file or a directory
	sharedMemory = "memory"
)

// sharedEntry is one path of a provider directory (home) kept in the store.
type sharedEntry struct {
	Home, Store, Kind string
}

// SharedReport is what one Share did, for the Runner's log.
type SharedReport struct {
	Linked, Adopted, Merged, BackedUp int
	Skipped                           []string
}

func (r SharedReport) String() string {
	return fmt.Sprintf("%d linked, %d moved to the shared store, %d merged, %d backed up", r.Linked, r.Adopted, r.Merged, r.BackedUp)
}

// SharedStore is the directory the subscriptions of this Runner share
// (SubscriptionState/shared).
func SharedStore(subscriptionState string) string {
	return filepath.Join(subscriptionState, "shared")
}

// Share links p's provider directory to the store. It is safe to call before
// every session start: an entry already linked costs one Lstat. Profiles
// without a private directory (the person's own sign-in, ACP agents) are left
// untouched: their directory is the person's.
func Share(store string, p Profile) (SharedReport, error) {
	var report SharedReport
	if p.Home == "" || p.Isolation != "environment" || (p.Provider != "claude" && p.Provider != "codex") {
		return report, nil
	}
	if !filepath.IsAbs(store) || !filepath.IsAbs(p.Home) {
		return report, errors.New("the shared store and the subscription directory must be absolute")
	}
	if err := os.MkdirAll(store, 0700); err != nil {
		return report, err
	}
	// Several Runners (Dev, Working) share one subscription state.
	lock, err := os.OpenFile(filepath.Join(store, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return report, err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return report, err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	s := sharer{store: store, home: p.Home, backup: filepath.Join(store, "backups", p.ID), report: &report}
	entries, err := sharedEntries(store, p)
	if err != nil {
		return report, err
	}
	var errs []error
	for _, e := range entries {
		if err := s.share(e); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Home, err))
		}
	}
	return report, errors.Join(errs...)
}

// sharedEntries lists what p's provider shares: fixed files, the children of
// shared directories, and Claude's memory of every project either side knows.
func sharedEntries(store string, p Profile) ([]sharedEntry, error) {
	var out []sharedEntry
	children := func(homeDir, storeDir string, skip ...string) error {
		names := map[string]bool{}
		for _, dir := range []string{filepath.Join(p.Home, homeDir), filepath.Join(store, storeDir)} {
			list, err := os.ReadDir(dir)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			for _, d := range list {
				names[d.Name()] = true
			}
		}
		for _, s := range skip {
			delete(names, s)
		}
		for _, name := range sortedNames(names) {
			if strings.HasPrefix(name, ".") {
				continue
			}
			out = append(out, sharedEntry{Home: filepath.Join(homeDir, name), Store: filepath.Join(storeDir, name), Kind: sharedChild})
		}
		return nil
	}
	// Skills follow the Agent Skills format both providers read.
	// skills/synced is Claude's copy of the account's own skills.
	if err := children("skills", "skills", "synced"); err != nil {
		return nil, err
	}
	if p.Provider == "codex" {
		return append(out, sharedEntry{Home: "AGENTS.md", Store: filepath.Join("codex", "AGENTS.md"), Kind: sharedFile}), nil
	}
	out = append(out, sharedEntry{Home: "CLAUDE.md", Store: filepath.Join("claude", "CLAUDE.md"), Kind: sharedFile})
	for _, dir := range []string{"agents", "commands", "output-styles"} {
		if err := children(dir, filepath.Join("claude", dir)); err != nil {
			return nil, err
		}
	}
	// Memory a subscription wrote before it was shared, or while it ran
	// outside Lazybox: merged into the store, not linked.
	if list, err := os.ReadDir(filepath.Join(p.Home, "projects")); err == nil {
		for _, d := range list {
			if info, err := os.Lstat(filepath.Join(p.Home, "projects", d.Name(), "memory")); err == nil && info.IsDir() && !strings.HasPrefix(d.Name(), ".") {
				out = append(out, sharedEntry{Home: filepath.Join("projects", d.Name(), "memory"), Store: filepath.Join("claude", "projects", d.Name(), "memory"), Kind: sharedMemory})
			}
		}
	}
	return out, nil
}

type sharer struct {
	store, home, backup string
	report              *SharedReport
}

func (s sharer) share(e sharedEntry) error {
	home, store := filepath.Join(s.home, e.Home), filepath.Join(s.store, e.Store)
	info, err := os.Lstat(home)
	switch {
	case err == nil && info.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(home)
		if err == nil && filepath.Clean(target) == store {
			return nil
		}
		// The person's own link: theirs to keep.
		s.report.Skipped = append(s.report.Skipped, e.Home)
		return nil
	case errors.Is(err, fs.ErrNotExist):
		if _, err := os.Lstat(store); err != nil {
			return nil
		}
		return s.link(home, store)
	case err != nil:
		return err
	}
	if e.Kind == sharedMemory {
		if !info.IsDir() {
			return nil
		}
		return s.adoptMemory(home, store, e.Home)
	}
	if (e.Kind == sharedFile && !info.Mode().IsRegular()) || (!info.IsDir() && !info.Mode().IsRegular()) {
		s.report.Skipped = append(s.report.Skipped, e.Home)
		return nil
	}
	_, err = os.Lstat(store)
	if errors.Is(err, fs.ErrNotExist) {
		if err = os.MkdirAll(filepath.Dir(store), 0700); err != nil {
			return err
		}
		if err = moveEntry(home, store); err != nil {
			return err
		}
		s.report.Adopted++
		return s.link(home, store)
	}
	if err != nil {
		return err
	}
	switch same, _ := sameTree(home, store); {
	case same:
		if err = os.RemoveAll(home); err != nil {
			return err
		}
		return s.link(home, store)
	case newer(home, store):
		// Two versions: the newer one is the shared one.
		if err = s.toBackup(store, e.Home+".shared"); err != nil {
			return err
		}
		if err = moveEntry(home, store); err != nil {
			return err
		}
		return s.link(home, store)
	}
	// What is left of home: the older version, or memory files the store
	// already has a newer copy of.
	if err = s.toBackup(home, e.Home); err != nil {
		return err
	}
	return s.link(home, store)
}

// adoptMemory merges a project's memory from home into the store and backs
// up what is left: older versions of files the store has newer.
func (s sharer) adoptMemory(home, store, rel string) error {
	if _, err := os.Lstat(store); errors.Is(err, fs.ErrNotExist) {
		if err = os.MkdirAll(filepath.Dir(store), 0700); err != nil {
			return err
		}
		if err = moveEntry(home, store); err != nil {
			return err
		}
		s.report.Adopted++
		return nil
	}
	if err := s.mergeMemory(home, store, rel); err != nil {
		return err
	}
	s.report.Merged++
	left, err := os.ReadDir(home)
	if err != nil {
		return err
	}
	for _, f := range left {
		if same, _ := sameTree(filepath.Join(home, f.Name()), filepath.Join(store, f.Name())); !same {
			return s.toBackup(home, rel)
		}
	}
	return os.RemoveAll(home)
}

// mergeMemory moves each memory file of home into store: one store lacks is
// moved, an identical one dropped, two versions keep the newer one (the
// other is backed up), and MEMORY.md gains the index lines it lacks.
func (s sharer) mergeMemory(home, store, rel string) error {
	files, err := os.ReadDir(home)
	if err != nil {
		return err
	}
	for _, f := range files {
		from, to := filepath.Join(home, f.Name()), filepath.Join(store, f.Name())
		toInfo, err := os.Lstat(to)
		if err == nil && !f.Type().IsRegular() {
			continue
		}
		if errors.Is(err, fs.ErrNotExist) {
			if err = moveEntry(from, to); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if same, _ := sameTree(from, to); same {
			continue
		}
		if f.Name() == "MEMORY.md" && f.Type().IsRegular() && toInfo.Mode().IsRegular() {
			if err = mergeIndex(from, to); err != nil {
				return err
			}
			continue
		}
		if newer(from, to) {
			if err = s.toBackup(to, filepath.Join(rel, f.Name()+".shared")); err != nil {
				return err
			}
			if err = moveEntry(from, to); err != nil {
				return err
			}
		}
	}
	return nil
}

// mergeIndex appends to MEMORY.md at to the lines of from it lacks.
func mergeIndex(from, to string) error {
	theirs, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	ours, err := os.ReadFile(to)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, line := range lines(ours) {
		have[strings.TrimSpace(line)] = true
	}
	var add []string
	for _, line := range lines(theirs) {
		if t := strings.TrimSpace(line); t != "" && !have[t] {
			have[t] = true
			add = append(add, line)
		}
	}
	if len(add) == 0 {
		return nil
	}
	if len(ours) > 0 && !bytes.HasSuffix(ours, []byte("\n")) {
		ours = append(ours, '\n')
	}
	return writeAtomic(to, append(ours, []byte(strings.Join(add, "\n")+"\n")...))
}

func lines(data []byte) []string {
	var out []string
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for scanner.Scan() {
		out = append(out, scanner.Text())
	}
	return out
}

func (s sharer) link(home, store string) error {
	if err := os.MkdirAll(filepath.Dir(home), 0700); err != nil {
		return err
	}
	if err := os.Symlink(store, home); err != nil {
		return err
	}
	s.report.Linked++
	return nil
}

// toBackup moves path under the profile's backups, stamped so a later
// backup of the same entry never replaces it.
func (s sharer) toBackup(path, rel string) error {
	target := filepath.Join(s.backup, rel+"."+time.Now().UTC().Format("20060102T150405.000000000"))
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	if err := moveEntry(path, target); err != nil {
		return err
	}
	s.report.BackedUp++
	return nil
}

// newer reports whether a was changed after b, a tree by its latest change.
func newer(a, b string) bool {
	ai, err := os.Lstat(a)
	if err != nil {
		return false
	}
	bi, err := os.Lstat(b)
	return err != nil || treeTime(a, ai).After(treeTime(b, bi))
}

// treeTime is the latest modification in a file or directory tree.
func treeTime(path string, info fs.FileInfo) time.Time {
	latest := info.ModTime()
	if !info.IsDir() {
		return latest
	}
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err == nil {
			if i, err := d.Info(); err == nil && i.ModTime().After(latest) {
				latest = i.ModTime()
			}
		}
		return nil
	})
	return latest
}

// sameTree reports whether two files, or two directory trees, hold the same
// names and bytes.
func sameTree(a, b string) (bool, error) {
	ai, err := os.Lstat(a)
	if err != nil {
		return false, err
	}
	bi, err := os.Lstat(b)
	if err != nil {
		return false, err
	}
	if ai.IsDir() != bi.IsDir() {
		return false, nil
	}
	if !ai.IsDir() {
		if ai.Size() != bi.Size() {
			return false, nil
		}
		ad, err := os.ReadFile(a)
		if err != nil {
			return false, err
		}
		bd, err := os.ReadFile(b)
		return err == nil && bytes.Equal(ad, bd), err
	}
	al, err := os.ReadDir(a)
	if err != nil {
		return false, err
	}
	bl, err := os.ReadDir(b)
	if err != nil || len(al) != len(bl) {
		return false, err
	}
	for i := range al {
		if al[i].Name() != bl[i].Name() {
			return false, nil
		}
		if same, err := sameTree(filepath.Join(a, al[i].Name()), filepath.Join(b, bl[i].Name())); !same || err != nil {
			return false, err
		}
	}
	return true, nil
}

// moveEntry renames, or copies and removes across file systems.
func moveEntry(from, to string) error {
	err := os.Rename(from, to)
	if err == nil || !errors.Is(err, syscall.EXDEV) {
		return err
	}
	if err = copyTree(from, to); err != nil {
		return err
	}
	return os.RemoveAll(from)
}

func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		target := filepath.Join(to, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(target, info.Mode().Perm()|0700)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case d.Type().IsRegular():
			in, err := os.Open(path)
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
			if err != nil {
				return err
			}
			if _, err = io.Copy(out, in); err != nil {
				out.Close()
				return err
			}
			return out.Close()
		}
		return nil
	})
}

func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".shared-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(0600)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func sortedNames(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func memoryPath(store, key string) string {
	return filepath.Join(store, "claude", "projects", key, "memory")
}

// MemoryDirectory is the shared auto-memory directory of the project cwd is
// in, as Claude Code keys it: the root of the git repository cwd is in (the
// main repository's for a worktree, so every worktree of a repository shares
// one memory), or cwd itself outside a repository; its real path with every
// character but letters and digits made a dash. A key Claude Code would
// shorten and hash (over 200 characters) answers "", and the session keeps
// Claude's own directory.
func MemoryDirectory(store, cwd string) string {
	if !filepath.IsAbs(store) || !filepath.IsAbs(cwd) {
		return ""
	}
	root := projectRoot(cwd)
	key := memoryKey(root)
	if key == "" {
		return ""
	}
	dir := memoryPath(store, key)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return ""
	}
	return dir
}

func memoryKey(root string) string {
	if len(root) > 200 {
		return ""
	}
	key := []byte(root)
	for i, c := range key {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			key[i] = '-'
		}
	}
	return string(key)
}

// projectRoot is the canonical root of the git repository dir is in, or dir.
func projectRoot(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	for at := dir; ; {
		dotGit := filepath.Join(at, ".git")
		if info, err := os.Lstat(dotGit); err == nil {
			if info.IsDir() {
				return at
			}
			if common := worktreeCommon(at, dotGit); common != "" {
				return common
			}
			return at
		}
		parent := filepath.Dir(at)
		if parent == at {
			return dir
		}
		at = parent
	}
}

// worktreeCommon is the main repository's root of a worktree whose .git file
// is dotGit: "gitdir: <main>/.git/worktrees/<name>", whose commondir names
// <main>/.git.
func worktreeCommon(at, dotGit string) string {
	data, err := os.ReadFile(dotGit)
	if err != nil {
		return ""
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		return ""
	}
	gitdir = strings.TrimSpace(gitdir)
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(at, gitdir)
	}
	common := gitdir
	if data, err = os.ReadFile(filepath.Join(gitdir, "commondir")); err == nil {
		common = strings.TrimSpace(string(data))
		if !filepath.IsAbs(common) {
			common = filepath.Join(gitdir, common)
		}
	}
	common = filepath.Clean(common)
	if real, err := filepath.EvalSymlinks(common); err == nil {
		common = real
	}
	if filepath.Base(common) != ".git" {
		return ""
	}
	return filepath.Dir(common)
}
