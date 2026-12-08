package collections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/ownerlock"
)

// Relocation is what Relocate changed under one worktree root.
type Relocation struct {
	// Records and Repositories count the workspace records and library
	// entries whose paths were rewritten.
	Records, Repositories int
	// Repaired counts the worktrees whose Git registration was repaired and
	// then passed the check a session's start applies.
	Repaired int
	// Skipped names worktrees that were left alone, with the reason: their
	// folder or their source repository is not on this computer.
	Skipped []string
	// Problems names worktrees that still fail the check after the repair.
	// The records are consistent and the Runner starts; each of these
	// workspaces refuses a session until it is fixed, as it would have before.
	Problems []string
}

// Relocate makes the store under root usable after its folder moved (ENVIRONMENTS.md,
// "Move the environments"). A workspace record names its own folder, each
// member's worktree and the source repository's Git directory by absolute
// path, and the Runner refuses records that disagree with where it finds them
// (validRoot, validate); Git keeps the same paths on both sides of a worktree.
//
// move maps a path from before the move to where it is now, and answers any
// other path unchanged. Relocate rewrites the library and every record with
// it, through the same types and writes the Runner uses, runs `git worktree
// repair` for every worktree that is present, then opens the store as a
// starting Runner does. It takes the store's lock, so it fails while a Runner
// owns the root, and it may be run again after a failure: a path already
// rewritten is not one move changes.
func Relocate(ctx context.Context, root string, move func(string) string) (Relocation, error) {
	var done Relocation
	if !filepath.IsAbs(root) {
		return done, errors.New("collection worktreeRoot must be absolute")
	}
	resolved, err := filepath.EvalSymlinks(root)
	if errors.Is(err, os.ErrNotExist) {
		return done, nil
	}
	if err != nil {
		return done, err
	}
	if resolved != root {
		return done, errors.New("worktree root is reached through a symlink; name the folder itself")
	}
	meta := filepath.Join(root, ".lazybox-collections")
	if _, err = os.Stat(filepath.Join(meta, "records")); errors.Is(err, os.ErrNotExist) {
		return done, nil
	} else if err != nil {
		return done, err
	}
	lock, err := ownerlock.Acquire(filepath.Join(meta, "lock"))
	if errors.Is(err, ownerlock.ErrHeld) {
		return done, errors.New("worktree root already owned by another Runner")
	}
	if err != nil {
		return done, err
	}
	run, cancel := context.WithCancel(ctx)
	m := &Manager{root: root, lock: lock, repos: map[string]Repository{}, common: map[string]string{}, items: map[string]Collection{}, ctx: run, cancel: cancel}
	library, records, err := m.relocateRecords(move, &done)
	if err == nil {
		m.repairWorktrees(ctx, library, records, &done)
	}
	if closeErr := m.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return done, err
	}
	// What a starting Runner does with this root, and what a session's start
	// asks of each worktree.
	opened, err := New(root, nil)
	if err != nil {
		return done, fmt.Errorf("the relocated workspace records do not open: %w", err)
	}
	defer opened.Close()
	for _, c := range opened.List() {
		for _, member := range c.Members {
			if _, statErr := os.Lstat(member.Path); statErr != nil {
				continue
			}
			if _, statErr := os.Stat(member.CommonDir); statErr != nil {
				continue
			}
			if err := opened.validate(ctx, member); err != nil {
				done.Problems = append(done.Problems, fmt.Sprintf("%s: %v", member.Path, err))
				continue
			}
			done.Repaired++
		}
	}
	return done, nil
}

// relocateRecords rewrites the library and the records, and answers both as
// they now are.
func (m *Manager) relocateRecords(move func(string) string, done *Relocation) ([]Repository, []Collection, error) {
	meta := filepath.Join(m.root, ".lazybox-collections")
	var library []Repository
	data, err := os.ReadFile(filepath.Join(meta, "repositories.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	if err == nil {
		if len(data) > 1<<20 || json.Unmarshal(data, &library) != nil || len(library) > 512 {
			return nil, nil, errors.New("invalid repository library; preserve it for inspection")
		}
		for i := range library {
			path, home := move(library[i].Path), move(library[i].Home)
			if path != library[i].Path || home != library[i].Home {
				library[i].Path, library[i].Home = path, home
				done.Repositories++
			}
		}
		if done.Repositories > 0 {
			if err = m.saveRepositories(append([]Repository(nil), library...)); err != nil {
				return nil, nil, err
			}
		}
	}
	entries, err := os.ReadDir(filepath.Join(meta, "records"))
	if err != nil {
		return nil, nil, err
	}
	var records []Collection
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".record-") {
			continue
		}
		if !strings.HasSuffix(entry.Name(), ".json") {
			return nil, nil, errors.New("unexpected collection record")
		}
		f, err := os.Open(filepath.Join(meta, "records", entry.Name()))
		if err != nil {
			return nil, nil, err
		}
		data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
		f.Close()
		if err != nil {
			return nil, nil, err
		}
		var c Collection
		if len(data) > 1<<20 || json.Unmarshal(data, &c) != nil || !component.MatchString(c.ID) || c.ID+".json" != entry.Name() {
			return nil, nil, errors.New("invalid collection record; preserve it for inspection")
		}
		changed := false
		set := func(field *string) {
			if now := move(*field); now != *field {
				*field, changed = now, true
			}
		}
		set(&c.Root)
		for i := range c.Members {
			set(&c.Members[i].Path)
			set(&c.Members[i].CommonDir)
		}
		if changed {
			if err = m.save(c); err != nil {
				return nil, nil, err
			}
			done.Records++
		}
		records = append(records, c)
	}
	return library, records, nil
}

// repairWorktrees has Git re-register every worktree that is present, from
// its repository: with the worktree's new path named there, `git worktree
// repair` fixes both sides whichever of the two moved.
func (m *Manager) repairWorktrees(ctx context.Context, library []Repository, records []Collection, done *Relocation) {
	// Git is run in the repository as the library names it (a bare copy or a
	// checkout), found by its Git directory.
	sources := map[string]string{}
	for _, r := range library {
		if common, err := m.openRepository(ctx, &r); err == nil {
			sources[common] = r.Path
		}
	}
	worktrees := map[string][]string{}
	for _, c := range records {
		for _, member := range c.Members {
			if member.Standalone || m.standaloneRoot(ctx, member.Path) {
				continue
			}
			if _, err := os.Lstat(member.Path); err != nil {
				// Never provisioned, or its workspace was deleted.
				if !errors.Is(err, os.ErrNotExist) || (member.Ready && c.State == "ready") {
					done.Skipped = append(done.Skipped, fmt.Sprintf("%s: %v", member.Path, err))
				}
				continue
			}
			if _, err := os.Stat(member.CommonDir); err != nil {
				done.Skipped = append(done.Skipped, fmt.Sprintf("%s: its repository %s is unavailable", member.Path, member.CommonDir))
				continue
			}
			worktrees[member.CommonDir] = append(worktrees[member.CommonDir], member.Path)
		}
	}
	commons := make([]string, 0, len(worktrees))
	for common := range worktrees {
		commons = append(commons, common)
	}
	sort.Strings(commons)
	for _, common := range commons {
		source := sources[common]
		if source == "" {
			source = common
		}
		// Each worktree is checked after this, so a failure here is also
		// named per worktree.
		if _, err := m.git(ctx, source, append([]string{"worktree", "repair", "--"}, worktrees[common]...)...); err != nil {
			done.Problems = append(done.Problems, fmt.Sprintf("%s: %v", source, err))
		}
	}
}
