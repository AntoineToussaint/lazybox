package accounts

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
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
	// sharedDerived is a file the store derives from the person's own (the
	// personal settings): a subscription's own version is backed up and
	// replaced by the link, never moved into the store.
	sharedDerived = "derived"
)

// sharedEntry is one path of a provider directory (home) kept in the store.
type sharedEntry struct {
	Home, Store, Kind string
}

// SharedReport is what one Share did, for the Runner's log.
type SharedReport struct {
	Linked, Adopted, Merged, BackedUp, Personal, Restored, Sources int
	Skipped                                                        []string
}

func (r SharedReport) String() string {
	return fmt.Sprintf("%d linked, %d moved to the shared store, %d merged, %d backed up, %d from the person's own configuration, %d restored, %d from skill sources", r.Linked, r.Adopted, r.Merged, r.BackedUp, r.Personal, r.Restored, r.Sources)
}

// Personal locates the person's own provider configuration: Claude Code's
// (CLAUDE_CONFIG_DIR, else ~/.claude) and Codex's (CODEX_HOME, else
// ~/.codex). It is read, never written. Empty fields: none.
type Personal struct {
	Claude, Codex string
}

// PersonalDirs locates the person's configuration with getenv, as the tools
// themselves do. A nil getenv locates none.
func PersonalDirs(getenv func(string) string) Personal {
	if getenv == nil {
		return Personal{}
	}
	var p Personal
	home := getenv("HOME")
	if dir := getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		p.Claude = dir
	} else if home != "" {
		p.Claude = filepath.Join(home, ".claude")
	}
	if dir := getenv("CODEX_HOME"); dir != "" {
		p.Codex = dir
	} else if home != "" {
		p.Codex = filepath.Join(home, ".codex")
	}
	return p
}

// accountSettings are the keys of Claude Code's settings.json that belong
// to an account or carry a credential, not to the person's preferences:
// they never leave the person's own configuration (CLAUDE_COMPLIANCE.md).
// env is among them: it may hold a token. disableClaudeAiConnectors is
// Lazybox's own setting (Settings → Documents and connectors).
var accountSettings = []string{"apiKeyHelper", "awsAuthRefresh", "awsCredentialExport", "env", "forceLoginMethod", "forceLoginOrgUUID", "otelHeadersHelper", "primaryApiKey", "disableClaudeAiConnectors", "enabledPlugins", "extraKnownMarketplaces"}

// lockStore holds the store's lock: several Runners (Dev, Working) share
// one subscription state.
func lockStore(store string) (func(), error) {
	if err := os.MkdirAll(store, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(store, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		lock.Close()
		return nil, err
	}
	return func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); lock.Close() }, nil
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
func Share(store string, p Profile, personal Personal) (SharedReport, error) {
	return ShareWith(store, p, personal, Skills{})
}

// ShareWith is Share, and links the skills a Runner chose from skill sources
// (skillsources.go).
func ShareWith(store string, p Profile, personal Personal, chosen Skills) (SharedReport, error) {
	var report SharedReport
	if p.Home == "" || p.Isolation != "environment" || (p.Provider != "claude" && p.Provider != "codex") {
		return report, nil
	}
	if !filepath.IsAbs(store) || !filepath.IsAbs(p.Home) {
		return report, errors.New("the shared store and the subscription directory must be absolute")
	}
	unlock, err := lockStore(store)
	if err != nil {
		return report, err
	}
	defer unlock()
	s := sharer{store: store, home: p.Home, backup: filepath.Join(store, "backups", p.ID), report: &report}
	var errs []error
	own := personal.Claude
	if p.Provider == "codex" {
		own = personal.Codex
	}
	// Before the person's own layer: a source's skill gives its name back to
	// a skill the person has added since.
	if err := s.skillSourceLayer(chosen, personal); err != nil {
		errs = append(errs, fmt.Errorf("skill sources: %w", err))
	}
	if err := s.personalLayer(own, p); err != nil {
		errs = append(errs, fmt.Errorf("personal configuration: %w", err))
	}
	// Skills follow one format for both providers: a skill the person keeps
	// for the other provider reaches this one too, after its own.
	other := personal.Codex
	if p.Provider == "codex" {
		other = personal.Claude
	}
	if err := s.personalSkills(other, p); err != nil {
		errs = append(errs, fmt.Errorf("personal skills: %w", err))
	}
	entries, err := sharedEntries(store, p)
	if err != nil {
		return report, err
	}
	for _, e := range entries {
		if err := s.share(e); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Home, err))
		}
	}
	return report, errors.Join(errs...)
}

// personalLayer puts the person's own configuration (own: ~/.claude or
// ~/.codex) in the store, so a subscription that never had it reads it:
// instructions, skills, sub-agents, commands and output styles are linked
// into the store where it has none of that name, and Claude's settings.json
// is derived without its account keys (accountSettings). The person's
// directory is read, never written. Where the store already holds a
// subscription's version of an entry, that version stays the shared one.
func (s sharer) personalLayer(own string, p Profile) error {
	if own == "" || !filepath.IsAbs(own) {
		return nil
	}
	own = filepath.Clean(own)
	// A subscription's own directory, or the store, is not the person's.
	if own == filepath.Clean(p.Home) || strings.HasPrefix(own+string(filepath.Separator), filepath.Clean(s.store)+string(filepath.Separator)) {
		return nil
	}
	if info, err := os.Stat(own); err != nil || !info.IsDir() {
		return nil
	}
	type pair struct{ own, store string }
	var files []pair
	dirs := []pair{{"skills", "skills"}}
	if p.Provider == "codex" {
		files = append(files, pair{"AGENTS.md", filepath.Join("codex", "AGENTS.md")})
	} else {
		files = append(files, pair{"CLAUDE.md", filepath.Join("claude", "CLAUDE.md")})
		for _, d := range []string{"agents", "commands", "output-styles"} {
			dirs = append(dirs, pair{d, filepath.Join("claude", d)})
		}
	}
	var errs []error
	for _, f := range files {
		errs = append(errs, s.seed(filepath.Join(own, f.own), filepath.Join(s.store, f.store)))
	}
	for _, d := range dirs {
		list, _ := os.ReadDir(filepath.Join(own, d.own))
		for _, e := range list {
			if strings.HasPrefix(e.Name(), ".") || (d.own == "skills" && e.Name() == "synced") {
				continue
			}
			errs = append(errs, s.seed(filepath.Join(own, d.own, e.Name()), filepath.Join(s.store, d.store, e.Name())))
		}
		// A link to an entry the person removed since is removed too.
		stale, _ := os.ReadDir(filepath.Join(s.store, d.store))
		for _, e := range stale {
			at := filepath.Join(s.store, d.store, e.Name())
			if target, err := os.Readlink(at); err == nil && strings.HasPrefix(target, own+string(filepath.Separator)) {
				if _, err := os.Stat(target); errors.Is(err, fs.ErrNotExist) {
					errs = append(errs, os.Remove(at))
				}
			}
		}
	}
	if p.Provider == "claude" {
		errs = append(errs, s.deriveSettings(filepath.Join(own, "settings.json"), filepath.Join(s.store, "claude", "settings.json")))
	}
	return errors.Join(errs...)
}

// personalSkills links the skills of own, the person's configuration for
// the other provider than p's, into the store where it has none of that
// name, and removes the links to skills the person removed since.
func (s sharer) personalSkills(own string, p Profile) error {
	if own == "" || !filepath.IsAbs(own) {
		return nil
	}
	own = filepath.Clean(own)
	if own == filepath.Clean(p.Home) || strings.HasPrefix(own+string(filepath.Separator), filepath.Clean(s.store)+string(filepath.Separator)) {
		return nil
	}
	var errs []error
	list, _ := os.ReadDir(filepath.Join(own, "skills"))
	for _, e := range list {
		if strings.HasPrefix(e.Name(), ".") || e.Name() == "synced" {
			continue
		}
		errs = append(errs, s.seed(filepath.Join(own, "skills", e.Name()), filepath.Join(s.store, "skills", e.Name())))
	}
	stale, _ := os.ReadDir(filepath.Join(s.store, "skills"))
	for _, e := range stale {
		at := filepath.Join(s.store, "skills", e.Name())
		if target, err := os.Readlink(at); err == nil && strings.HasPrefix(target, own+string(filepath.Separator)) {
			if _, err := os.Stat(target); errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, os.Remove(at))
			}
		}
	}
	return errors.Join(errs...)
}

// withdrawDerived reconciles a subscription's link to a derived file: once
// the store no longer has it (the person removed their settings), the link
// is removed and the subscription's own version, kept aside when the link
// was made, comes back. Without one, the subscription has none, as before.
func (s sharer) withdrawDerived(home, store, rel string) error {
	if _, err := os.Stat(store); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	saved, _ := filepath.Glob(filepath.Join(s.backup, rel+".*"))
	sort.Strings(saved) // stamped: the last is the newest
	for i := len(saved) - 1; i >= 0; i-- {
		if info, err := os.Lstat(saved[i]); err != nil || !info.Mode().IsRegular() {
			continue
		}
		// The saved file replaces the link in one rename: until it has, the
		// link stays, so a restoration that fails is tried again next time.
		staged := saved[i]
		if err := os.Rename(staged, home); err != nil {
			if !errors.Is(err, syscall.EXDEV) {
				return err
			}
			data, err := os.ReadFile(staged)
			if err != nil {
				return err
			}
			if err = writeAtomic(home, data); err != nil {
				return err
			}
			_ = os.Remove(staged)
		}
		s.report.Restored++
		return nil
	}
	return os.Remove(home)
}

// seed links the store's entry to the person's own where the store has
// none: the person's later changes reach every subscription.
func (s sharer) seed(own, store string) error {
	if _, err := os.Stat(own); err != nil {
		if target, err := os.Readlink(store); err == nil && target == own {
			return os.Remove(store)
		}
		return nil
	}
	if _, err := os.Lstat(store); err == nil {
		if target, err := os.Readlink(store); err == nil && target == own {
			return nil
		}
		if same, _ := sameTree(own, store); !same {
			s.report.Skipped = append(s.report.Skipped, store+" (the subscriptions' version differs from "+own+")")
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(store), 0700); err != nil {
		return err
	}
	if err := os.Symlink(own, store); err != nil {
		return err
	}
	s.report.Personal++
	return nil
}

// deriveSettings writes the person's settings.json without its account
// keys to the store, owner only; without one (or unreadable), the store has
// none and each subscription keeps its own.
func (s sharer) deriveSettings(own, store string) error {
	data, err := os.ReadFile(own)
	if errors.Is(err, fs.ErrNotExist) {
		if err = os.Remove(store); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if err != nil {
		return err
	}
	var settings map[string]json.RawMessage
	if err = json.Unmarshal(data, &settings); err != nil {
		s.report.Skipped = append(s.report.Skipped, own+" (not JSON)")
		return nil
	}
	for _, key := range accountSettings {
		delete(settings, key)
	}
	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	if current, err := os.ReadFile(store); err == nil && bytes.Equal(current, out) {
		return nil
	}
	if err = os.MkdirAll(filepath.Dir(store), 0700); err != nil {
		return err
	}
	return writeAtomic(store, out)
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
	out = append(out, sharedEntry{Home: "CLAUDE.md", Store: filepath.Join("claude", "CLAUDE.md"), Kind: sharedFile},
		sharedEntry{Home: "settings.json", Store: filepath.Join("claude", "settings.json"), Kind: sharedDerived})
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
			if e.Kind == sharedDerived {
				return s.withdrawDerived(home, store, e.Home)
			}
			// The store no longer has it (a skill no longer chosen from its
			// source, an entry the person removed): a link to nothing goes.
			if e.Kind == sharedChild {
				if _, err := os.Lstat(store); errors.Is(err, fs.ErrNotExist) {
					return os.Remove(home)
				}
			}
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
	if e.Kind == sharedDerived {
		// The store's version is derived from the person's own: the
		// subscription's own file is kept aside, never merged into it.
		if _, err := os.Lstat(store); err != nil || !info.Mode().IsRegular() {
			return nil
		}
		if same, _ := sameTree(home, store); same {
			if err = os.Remove(home); err != nil {
				return err
			}
		} else if err = s.toBackup(home, e.Home); err != nil {
			return err
		}
		return s.link(home, store)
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
// in: the root of the git repository cwd is in (the main repository's for a
// worktree, so every worktree of a repository shares one memory), or cwd
// itself outside a repository. It is keyed by the root's real path and its
// SHA-256 (memoryKey), so two repositories never share one, whatever their
// paths. Memory kept under Claude Code's own name for the project (its path
// with every character but letters and digits made a dash, which two paths
// can share) is merged in by the first project that claims that name
// (adoptLegacyMemory).
func MemoryDirectory(store, cwd string) string {
	if !filepath.IsAbs(store) || !filepath.IsAbs(cwd) {
		return ""
	}
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}
	root := projectRoot(cwd)
	dir := memoryPath(store, memoryKey(root))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return ""
	}
	if unlock, err := lockStore(store); err == nil {
		adoptLegacyMemory(store, root, cwd, dir)
		unlock()
	}
	return dir
}

// memoryKey names root's memory in the store: its last characters made
// readable, then 12 hex digits of the SHA-256 of the whole path.
func memoryKey(root string) string {
	slug := legacyKey(root)
	if len(slug) > 80 {
		slug = slug[len(slug)-80:]
	}
	sum := sha256.Sum256([]byte(root))
	return slug + "-" + hex.EncodeToString(sum[:6])
}

// legacyKey is Claude Code's own name for a project directory: the path
// with every character but letters and digits made a dash. "/src/foo-bar"
// and "/src/foo/bar" share it.
func legacyKey(root string) string {
	key := []byte(root)
	for i, c := range key {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			key[i] = '-'
		}
	}
	return string(key)
}

// legacyClaim records, beside memory kept under a legacy name, the project
// root that merged it.
const legacyClaim = ".claimed-by"

// adoptLegacyMemory merges into dir the memory the store holds under
// Claude Code's own names for root and cwd (what subscriptions wrote before
// memory was shared). A name is lossy, so the first root to merge it claims
// it; memory under a name another root claimed stays where it is, never
// merged automatically, and is reported. Holds the store's lock.
func adoptLegacyMemory(store, root, cwd, dir string) {
	seen := map[string]bool{}
	for _, at := range []string{root, cwd} {
		key := legacyKey(at)
		if seen[key] {
			continue
		}
		seen[key] = true
		legacy := memoryPath(store, key)
		if info, err := os.Stat(legacy); err != nil || !info.IsDir() {
			continue
		}
		claim := filepath.Join(filepath.Dir(legacy), legacyClaim)
		if owner, err := os.ReadFile(claim); err == nil && string(owner) != root {
			log.Printf("shared memory: %s is claimed by %s; not merged into %s", legacy, owner, root)
			continue
		} else if errors.Is(err, fs.ErrNotExist) {
			if err = writeAtomic(claim, []byte(root)); err != nil {
				continue
			}
		}
		var report SharedReport
		s := sharer{store: store, backup: filepath.Join(store, "backups", "legacy-memory"), report: &report}
		rel := filepath.Join("projects", key, "memory")
		if err := s.mergeMemory(legacy, dir, rel); err != nil {
			log.Printf("shared memory: merging %s: %v", legacy, err)
			continue
		}
		left, _ := os.ReadDir(legacy)
		kept := false
		for _, f := range left {
			if same, _ := sameTree(filepath.Join(legacy, f.Name()), filepath.Join(dir, f.Name())); !same {
				kept = true
			}
		}
		if kept {
			_ = s.toBackup(legacy, rel)
		} else {
			_ = os.RemoveAll(legacy)
		}
	}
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
