package collections

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

const ignoredFiles = "Git-ignored files"

type DeletionPreview struct {
	OnlyIgnoredFiles         bool
	Active                   []string
	Dirty                    []string
	DiscardReasons           []string
	FilesOutsideRepositories bool
	Blocked                  string
	// Repairs are members whose source copy is gone but whose repository is
	// registered again: RepairMember makes them usable instead of deleting.
	Repairs []MemberRepair
}

func (m *Manager) deletionPreview(ctx context.Context, c Collection, active func(string) bool) (DeletionPreview, error) {
	p := DeletionPreview{}
	if c.OwnershipUncertain {
		p.Blocked = "Previous process ownership is unconfirmed; reconcile the workspace before deleting it."
		return p, nil
	}
	for _, id := range c.OwnerExecutionIDs {
		if active(id) {
			p.Active = append(p.Active, id)
		}
	}
	root, err := filepath.EvalSymlinks(c.Root)
	if errors.Is(err, os.ErrNotExist) && c.State == "deleting" {
		return p, nil
	}
	if err != nil || root != c.Root || !validRoot(m.root, c) {
		return p, errors.New("workspace root moved or replaced; cleanup refused")
	}
	ignoredOnly := 0
	names := map[string]bool{}
	for _, member := range c.Members {
		names[member.Name] = true
		if _, err = os.Lstat(member.Path); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if reason, isClone := m.separateClone(ctx, c, member); isClone {
			m.mu.Lock()
			dependencyErr := m.cloneHasDependents(ctx, member)
			m.mu.Unlock()
			if dependencyErr != nil {
				p.Blocked = member.Name + ": " + dependencyErr.Error()
				return p, nil
			}
			p.Dirty = append(p.Dirty, member.Name)
			p.DiscardReasons = append(p.DiscardReasons, reason)
			continue
		}
		if err = m.validate(ctx, member); err != nil {
			m.mu.Lock()
			m.reopenLocked(ctx, member.RepositoryID)
			repo, ok := m.repos[member.RepositoryID]
			verified := ok && m.common[repo.ID] == member.CommonDir
			m.mu.Unlock()
			if missingMemberSource(c, member) && missingWorktreeLink(member.Path, member.CommonDir) {
				if plan, ok := m.planRepair(ctx, c, member); ok {
					p.Repairs = append(p.Repairs, plan.MemberRepair)
				}
				p.Dirty = append(p.Dirty, member.Name)
				p.DiscardReasons = append(p.DiscardReasons, member.Name+": the source Git directory is unavailable at its recorded path. Discarding removes the remaining workspace files. If the clone was moved or unmounted, run git worktree prune in it after deletion to release the branch.")
				continue
			}
			if verified && member.Path == filepath.Join(c.Root, member.Name) && missingWorktreeLink(member.Path, member.CommonDir) {
				// A pruned registration leaves ordinary files in the owned
				// workspace. Both cases require explicit discard consent. Its
				// own copy is there (cloned again, or restored): repair
				// re-attaches the checkout to it instead.
				if plan, ok := m.planRepair(ctx, c, member); ok {
					p.Repairs = append(p.Repairs, plan.MemberRepair)
				}
				p.Dirty = append(p.Dirty, member.Name)
				p.DiscardReasons = append(p.DiscardReasons, member.Name+": files remain after Git worktree registration was removed.")
				continue
			}
			if other, ok := foreignWorktree(c, member); ok {
				// Its source was re-cloned or replaced and the checkout
				// re-added from the new clone. Its commits are that
				// repository's; only the checkout's files go.
				reason := member.Name + ": its checkout now belongs to another repository (" + other + ") than the one Lazybox recorded, so it cannot be removed as this workspace's worktree. Discarding deletes its files; that repository keeps its commits and branches, and its record of this checkout is pruned."
				if changed, err := m.worktreeFileReason(ctx, member.Path); err == nil && changed != "" {
					reason += " It has " + changed + "."
				}
				p.Dirty = append(p.Dirty, member.Name)
				p.DiscardReasons = append(p.DiscardReasons, reason)
				continue
			}
			if reason, ok := m.separateClone(ctx, c, member); ok {
				p.Dirty = append(p.Dirty, member.Name)
				p.DiscardReasons = append(p.DiscardReasons, reason)
				continue
			}
			return p, fmt.Errorf("%s: %w", member.Name, err)
		}
		reason, err := m.worktreeFileReason(ctx, member.Path)
		if err == nil && (reason == "" || reason == ignoredFiles) {
			history, historyErr := m.unsavedHistory(ctx, member.Path)
			if historyErr != nil {
				return p, historyErr
			}
			switch {
			case reason == "":
				reason = history
			case history != "":
				reason += " and " + history
			default:
				ignoredOnly++
			}
		}
		if err != nil {
			return p, err
		}
		if reason != "" {
			p.Dirty = append(p.Dirty, member.Name)
			p.DiscardReasons = append(p.DiscardReasons, member.Name+": "+reason+".")
		}
	}
	entries, err := os.ReadDir(c.Root)
	if err != nil {
		return p, err
	}
	for _, entry := range entries {
		if entry.Name() == instructionsFile && hasInstructionsLink(c, m.instructionsLinkTarget()) {
			continue
		}
		if !names[entry.Name()] {
			p.FilesOutsideRepositories = true
		}
	}
	p.OnlyIgnoredFiles = ignoredOnly > 0 && ignoredOnly == len(p.Dirty) && !p.FilesOutsideRepositories
	return p, nil
}

func (m *Manager) worktreeFileReason(ctx context.Context, path string) (string, error) {
	changed, err := m.git(ctx, path, "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none")
	if err != nil {
		return "", err
	}
	// Apply the generated-directory exclusions only to ignored files. Tracked changes
	// and untracked dependencies still appear in the ordinary status above.
	args := []string{"ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "--no-empty-directory", "--", "."}
	for _, dir := range []string{"node_modules", "build", "dist", "target", "coverage", ".next", ".cache"} {
		args = append(args, ":(exclude,glob)**/"+dir+"/**")
	}
	ignored, err := m.git(ctx, path, args...)
	if err != nil {
		return "", err
	}
	switch {
	case changed != "" && ignored != "":
		return "uncommitted or untracked files and Git-ignored files", nil
	case changed != "":
		return "uncommitted or untracked files", nil
	case ignored != "":
		return ignoredFiles, nil
	}
	return "", nil
}

// inProgressMarkers are the Git administrative paths that exist while an
// operation that stopped part-way (rebase, merge, cherry-pick, revert, bisect)
// waits for the user. Its state lives in the worktree's own Git directory, so
// removing the worktree throws the operation away.
var inProgressMarkers = []struct{ path, operation string }{
	{"rebase-merge", "rebase"}, {"rebase-apply", "rebase"}, {"MERGE_HEAD", "merge"},
	{"CHERRY_PICK_HEAD", "cherry-pick"}, {"REVERT_HEAD", "revert"}, {"sequencer", "cherry-pick or revert"},
	{"BISECT_LOG", "bisect"},
}

// unsavedHistory names what removing the checkout at path would lose that
// `git status` does not show: commits on no branch, or an operation in
// progress. It returns "" when HEAD is on a branch and nothing is in progress.
// Removing a worktree deletes its HEAD reflog, so a commit only HEAD reaches
// becomes garbage.
func (m *Manager) unsavedHistory(ctx context.Context, path string) (string, error) {
	args := []string{"rev-parse"}
	for _, marker := range inProgressMarkers {
		args = append(args, "--git-path", marker.path)
	}
	out, err := m.git(ctx, path, args...)
	if err != nil {
		return "", err
	}
	paths := strings.Split(out, "\n")
	if len(paths) != len(inProgressMarkers) {
		return "", fmt.Errorf("git rev-parse --git-path returned %d paths for %d markers", len(paths), len(inProgressMarkers))
	}
	for i, marker := range paths {
		if !filepath.IsAbs(marker) {
			marker = filepath.Join(path, marker)
		}
		if _, err := os.Lstat(marker); err == nil {
			return "a " + inProgressMarkers[i].operation + " is in progress", nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	// A branch always contains the HEAD that names it, so a symbolic HEAD
	// leaves nothing unreachable. A detached HEAD is treated as unsaved even
	// when a ref happens to contain it today, as RemoveRepositoryMember does.
	if _, err := m.git(ctx, path, "symbolic-ref", "-q", "HEAD"); err != nil {
		return "HEAD is detached; its commits may be on no branch", nil
	}
	return "", nil
}

func (m *Manager) PreviewDeletion(ctx context.Context, id string, active func(string) bool) (DeletionPreview, error) {
	c, err := m.Get(id)
	if err != nil {
		return DeletionPreview{}, err
	}
	if c.State == "deleted" {
		return DeletionPreview{}, nil
	}
	return m.deletionPreview(ctx, c, active)
}

// BeginDeletion durably fences new attachments before any process is stopped.
func (m *Manager) BeginDeletion(ctx context.Context, id, name string, discard, stop, keepArtifacts bool, active func(string) bool) (Collection, error) {
	c, err := m.Get(id)
	if err != nil {
		return Collection{}, err
	}
	if name != c.Name {
		return Collection{}, errors.New("workspace name confirmation does not match")
	}
	if c.State == "deleted" {
		return c, nil
	}
	p, err := m.deletionPreview(ctx, c, active)
	if err != nil {
		return Collection{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.finishingDeletion[id] || !reflect.DeepEqual(c, clone(m.items[id])) {
		return Collection{}, errors.New("workspace changed while checking deletion; retry")
	}
	if p.Blocked != "" {
		return Collection{}, errors.New(p.Blocked)
	}
	if len(p.Active) > 0 && !stop {
		return Collection{}, errors.New("explicitly stop workspace sessions and commands before deletion")
	}
	if (len(p.Dirty) > 0 || p.FilesOutsideRepositories) && !discard {
		return Collection{}, errors.New("workspace contains changed, untracked or ignored files, commits on no branch, or an unfinished rebase or merge; explicitly choose discard to delete them")
	}
	if c.State == "deleting" && c.KeepArtifacts != keepArtifacts {
		return Collection{}, errors.New("artifact choice cannot change once workspace deletion has begun")
	}
	c.KeepArtifacts = keepArtifacts
	c.State = "deleting"
	c.Error = ""
	if err = m.save(c); err != nil {
		return Collection{}, err
	}
	return clone(c), nil
}

// FinishDeletion removes Git registrations through Git. Branches and saved
// conversation evidence are retained; credentials and source clones are untouched.
func (m *Manager) FinishDeletion(ctx context.Context, id string, discard bool, active func(string) bool) (Collection, error) {
	m.mu.Lock()
	c, ok := m.items[id]
	if !ok {
		m.mu.Unlock()
		return Collection{}, os.ErrNotExist
	}
	c = clone(c)
	if c.State == "deleted" {
		m.mu.Unlock()
		return c, nil
	}
	if m.closed || c.State != "deleting" || m.finishingDeletion[id] {
		m.mu.Unlock()
		return Collection{}, errors.New("workspace deletion has not begun or cleanup is already running")
	}
	if m.finishingDeletion == nil {
		m.finishingDeletion = make(map[string]bool)
	}
	m.finishingDeletion[id] = true
	m.deletionWorkers.Add(1)
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.finishingDeletion, id)
		m.mu.Unlock()
		m.deletionWorkers.Done()
	}()
	fail := func(err error) (Collection, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		current := m.items[id]
		current.Error = err.Error()
		return clone(current), errors.Join(err, m.save(current))
	}
	p, err := m.deletionPreview(ctx, c, active)
	if err != nil {
		return fail(err)
	}
	if p.Blocked != "" || len(p.Active) > 0 {
		return fail(errors.New("workspace still has active or unconfirmed processes"))
	}
	if (len(p.Dirty) > 0 || p.FilesOutsideRepositories) && !discard {
		return fail(errors.New("workspace files changed during shutdown; review and explicitly discard before retrying"))
	}
	// Persist release before removing files so a crash cannot leave stale
	// owners attached to an already-removed checkout.
	m.mu.Lock()
	current := m.items[id]
	current.OwnerExecutionIDs = nil
	current.syncOwners()
	err = m.save(current)
	m.mu.Unlock()
	if err != nil {
		return Collection{}, err
	}
	// Discarding removes whatever is in the folder, read-only trees included
	// (a Go module cache), before Git removes the worktrees inside it.
	if discard {
		if err = makeRemovable(c.Root); err != nil {
			return fail(err)
		}
	}
	// Repositories whose stale record of a deleted checkout is pruned once
	// its files are gone.
	var prune []string
	for _, member := range c.Members {
		m.mu.Lock()
		m.reopenLocked(ctx, member.RepositoryID)
		repo, ok := m.repos[member.RepositoryID]
		verified := ok && m.common[repo.ID] == member.CommonDir
		m.mu.Unlock()
		if other, foreign := foreignWorktree(c, member); foreign {
			if !discard {
				return fail(fmt.Errorf("%s: its checkout belongs to another repository; review and explicitly discard", member.Name))
			}
			prune = append(prune, other)
			continue // Its files go with the workspace folder below.
		}
		if _, clone := m.separateClone(ctx, c, member); clone {
			m.mu.Lock()
			dependencyErr := m.cloneHasDependents(ctx, member)
			m.mu.Unlock()
			if dependencyErr != nil {
				return fail(dependencyErr)
			}
			if !discard {
				return fail(fmt.Errorf("%s: a separate clone took its place; review and explicitly discard", member.Name))
			}
			// Its recorded repository may still list the checkout it replaced.
			if _, err := os.Stat(member.CommonDir); err == nil {
				prune = append(prune, member.CommonDir)
			}
			continue // The clone goes with the workspace folder below.
		}
		if missingMemberSource(c, member) {
			if _, err := os.Lstat(member.Path); errors.Is(err, os.ErrNotExist) {
				continue // A previous attempt may already have removed this member.
			}
			if discard && missingWorktreeLink(member.Path, member.CommonDir) {
				continue
			}
		}
		if !verified {
			return fail(errors.New("source repository changed; cleanup refused"))
		}
		if discard && member.Path == filepath.Join(c.Root, member.Name) && missingWorktreeLink(member.Path, member.CommonDir) {
			registered, err := m.registeredWorktree(ctx, repo, member.Path)
			if err != nil || !missingWorktreeLink(member.Path, member.CommonDir) {
				return fail(errors.New("damaged worktree changed during deletion; retry to check it again"))
			}
			if !registered {
				// Only the workspace files remain for RemoveAll below.
				continue
			}
			// Git can recreate a missing link from its registration. It can
			// emit a diagnostic for the broken link even after repairing it.
			_, repairErr := m.git(ctx, repo.Path, "worktree", "repair", "--", member.Path)
			if err := m.validate(ctx, member); err != nil {
				return fail(errors.Join(errors.New("could not repair the member's missing Git link"), repairErr, err))
			}
		}
		if err = m.removeRegisteredWorktree(ctx, repo, member, discard); err != nil {
			return fail(err)
		}
	}
	if discard {
		err = os.RemoveAll(c.Root)
	} else {
		if err = removeInstructionsLink(c, m.instructionsLinkTarget()); err == nil {
			err = os.Remove(c.Root)
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fail(err)
	}
	for _, common := range prune {
		// Prune drops only records whose checkout is gone: nothing live in
		// that repository is touched. Best effort: a stale record only
		// keeps its branch from being checked out elsewhere.
		_, _ = m.git(ctx, common, "worktree", "prune")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c = m.items[id]
	c.State = "deleted"
	c.Error = ""
	if err = m.save(c); err != nil {
		return Collection{}, err
	}
	return clone(c), nil
}

// removeWorktree also accepts an already-removed worktree so callers can retry
// after Git succeeds and saving the workspace record fails.
func (m *Manager) removeWorktree(ctx context.Context, member Member, discard bool) error {
	m.reopenLocked(ctx, member.RepositoryID)
	repo, ok := m.repos[member.RepositoryID]
	if !ok || m.common[repo.ID] != member.CommonDir {
		return errors.New("source repository changed; cleanup refused")
	}
	return m.removeRegisteredWorktree(ctx, repo, member, discard)
}

func missingMemberSource(c Collection, member Member) bool {
	if member.Path != filepath.Join(c.Root, member.Name) || !filepath.IsAbs(member.CommonDir) {
		return false
	}
	_, err := os.Lstat(member.CommonDir)
	return errors.Is(err, os.ErrNotExist)
}

// A missing link can be recreated. Existing Git metadata, symlinks and
// non-directories are left alone even if the path was once registered. A
// .git file still counts as missing when it names a removed administrative
// directory of this repository (<common>/worktrees/<name>).
func missingWorktreeLink(path, commonDir string) bool {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil || canonical != path {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	// A Git administrative directory (including a bare repository) can
	// itself occupy this path without a .git entry. Its HEAD and object
	// store or commondir must never be treated as disposable checkout files.
	missing := func(name string) bool {
		_, err := os.Lstat(filepath.Join(path, name))
		return errors.Is(err, os.ErrNotExist)
	}
	if !missing("HEAD") && (!missing("objects") || !missing("commondir")) {
		return false
	}
	return missing(".git") || danglingGitFile(filepath.Join(path, ".git"), commonDir)
}

// danglingGitFile reports whether link is a regular .git file whose gitdir is
// a removed <commonDir>/worktrees/<name>. A file pointing anywhere else, or at
// a directory that still exists, is somebody's live metadata.
func danglingGitFile(link, commonDir string) bool {
	info, err := os.Lstat(link)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return false
	}
	data, err := os.ReadFile(link)
	if err != nil {
		return false
	}
	target, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
	if !ok || target == "" || strings.ContainsAny(target, "\n\r") {
		return false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(link), target)
	}
	target = filepath.Clean(target)
	if filepath.Base(filepath.Dir(target)) != "worktrees" || filepath.Base(target) == "worktrees" {
		return false
	}
	common, err := filepath.EvalSymlinks(filepath.Dir(filepath.Dir(target)))
	if errors.Is(err, os.ErrNotExist) && filepath.Dir(filepath.Dir(target)) == commonDir {
		_, missing := os.Lstat(commonDir)
		return errors.Is(missing, os.ErrNotExist)
	}
	if err != nil || common != commonDir {
		return false
	}
	_, err = os.Lstat(target)
	return errors.Is(err, os.ErrNotExist)
}

func (m *Manager) registeredWorktree(ctx context.Context, repo Repository, path string) (bool, error) {
	field := worktreeField{want: "worktree " + path}
	err := m.gitOutput(ctx, repo.Path, &field, "worktree", "list", "--porcelain", "-z")
	return field.found, err
}

// Match a complete NUL-terminated porcelain field across arbitrary writes.
// A lock reason or a long list of unrelated worktrees uses no extra memory.
type worktreeField struct {
	want    string
	matched int
	found   bool
}

func (f *worktreeField) Write(data []byte) (int, error) {
	for _, ch := range data {
		if ch == 0 {
			f.found = f.found || f.matched == len(f.want)
			f.matched = 0
		} else if f.matched >= 0 && f.matched < len(f.want) && f.want[f.matched] == ch {
			f.matched++
		} else {
			f.matched = -1
		}
	}
	return len(data), nil
}

func (m *Manager) removeRegisteredWorktree(ctx context.Context, repo Repository, member Member, discard bool) error {
	registered, err := m.registeredWorktree(ctx, repo, member.Path)
	if err != nil {
		return err
	}
	if !registered {
		if _, err = os.Lstat(member.Path); !errors.Is(err, os.ErrNotExist) {
			return errors.New("worktree registration disappeared but its path remains")
		}
		return nil
	}
	args := []string{"worktree", "remove"}
	if discard {
		args = append(args, "--force")
	}
	args = append(args, "--", member.Path)
	if _, err = m.git(ctx, repo.Path, args...); err != nil {
		return err
	}
	return nil
}

// makeRemovable gives the owner write and search permission on every
// directory under root that lacks them, so removing the tree can unlink its
// entries: Go makes its module cache read-only (a GOMODCACHE inside a
// checkout), and `go clean -modcache` does the same before removing one.
// Links are never followed, so nothing outside root changes.
func makeRemovable(root string) error {
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if perm := info.Mode().Perm(); perm&0o700 != 0o700 {
			return os.Chmod(path, perm|0o700)
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// foreignWorktree reports the repository (its common Git directory) a member
// now belongs to when its checkout, in its own place in the workspace, is a
// worktree of another repository than the one Lazybox recorded: its .git is a
// file naming <other>/worktrees/<name>. A Git directory or a whole repository
// in its place is not a checkout and never counts: its commits may exist
// nowhere else.
func foreignWorktree(c Collection, member Member) (string, bool) {
	if member.Path != filepath.Join(c.Root, member.Name) {
		return "", false
	}
	if canonical, err := filepath.EvalSymlinks(member.Path); err != nil || canonical != member.Path {
		return "", false
	}
	link := filepath.Join(member.Path, ".git")
	info, err := os.Lstat(link)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	data, err := os.ReadFile(link)
	if err != nil {
		return "", false
	}
	admin, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		return "", false
	}
	admin = strings.TrimSpace(admin)
	if !filepath.IsAbs(admin) {
		admin = filepath.Join(member.Path, admin)
	}
	if filepath.Base(filepath.Dir(admin)) != "worktrees" {
		return "", false
	}
	other, err := filepath.EvalSymlinks(filepath.Dir(filepath.Dir(admin)))
	if err != nil || other == member.CommonDir {
		return "", false
	}
	if _, err := os.Stat(filepath.Join(admin, "gitdir")); err != nil {
		return "", false
	}
	return other, true
}

// separateClone reports a member whose place in the workspace holds a whole,
// non-bare clone instead of its checkout (an agent cloned the repository
// there, say to cut a release), with what discarding it loses: commits on no
// remote, changes, stashes. A bare repository is not a clone a person works
// in and never counts.
func (m *Manager) separateClone(ctx context.Context, c Collection, member Member) (string, bool) {
	if member.Path != filepath.Join(c.Root, member.Name) {
		return "", false
	}
	if canonical, err := filepath.EvalSymlinks(member.Path); err != nil || canonical != member.Path {
		return "", false
	}
	if info, err := os.Lstat(filepath.Join(member.Path, ".git")); err != nil || !info.IsDir() {
		return "", false
	}
	if top, err := m.git(ctx, member.Path, "rev-parse", "--show-toplevel"); err != nil || top != member.Path {
		return "", false
	}
	if bare, err := m.git(ctx, member.Path, "rev-parse", "--is-bare-repository"); err != nil || bare != "false" {
		return "", false
	}
	remote, _ := m.git(ctx, member.Path, "config", "--get", "remote.origin.url")
	if remote == "" {
		remote = "no remote"
	}
	var lost []string
	// "On its remote" is what the clone last saw there. A remote that is a
	// folder on this machine can be checked, and one that is gone holds nothing.
	remoteGone := false
	if folder, local := localRemote(member.Path, remote); local {
		if _, err := os.Stat(folder); err != nil {
			remoteGone = true
			lost = append(lost, "every commit in it (its remote, "+folder+", is gone)")
		}
	}
	if remoteGone {
		// Counted above: all of them.
	} else if out, err := m.git(ctx, member.Path, "rev-list", "--count", "HEAD", "--branches", "--not", "--remotes"); err != nil {
		lost = append(lost, "commits Lazybox could not check against its remote")
	} else if n := strings.TrimSpace(out); n != "0" {
		word := "commits"
		if n == "1" {
			word = "commit"
		}
		lost = append(lost, n+" "+word+" on no remote")
	}
	if changed, err := m.worktreeFileReason(ctx, member.Path); err != nil {
		lost = append(lost, "changes Lazybox could not check")
	} else if changed != "" {
		lost = append(lost, changed)
	}
	if stashes, err := m.git(ctx, member.Path, "stash", "list"); err == nil && strings.TrimSpace(stashes) != "" {
		lost = append(lost, "stashed changes")
	}
	reason := member.Name + ": a separate clone (" + remote + ") took the place of its checkout, so Lazybox cannot remove it as this workspace's worktree. Discarding deletes the clone"
	if len(lost) == 0 {
		reason += "; everything in it is on its remote."
	} else {
		reason += " and what exists only in it: " + strings.Join(lost, ", ") + "."
	}
	return reason, true
}

// localRemote reports the folder a clone's remote names when it is one on
// this machine (an absolute or relative path, or a file:// URL), not a host.
func localRemote(clone, remote string) (string, bool) {
	if path, ok := strings.CutPrefix(remote, "file://"); ok {
		return filepath.Clean(path), path != ""
	}
	switch {
	case filepath.IsAbs(remote):
		return filepath.Clean(remote), true
	case strings.HasPrefix(remote, "./") || strings.HasPrefix(remote, "../") || remote == "." || remote == "..":
		return filepath.Join(clone, remote), true
	}
	return "", false
}
