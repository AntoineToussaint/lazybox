package collections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitidentity"
)

// A standalone member owns history the registered source may never have seen.
// Repair gives that complete Git store its own retained source registration;
// it never merges refs into another workspace's source or a person's home.
func (m *Manager) planCloneRepair(ctx context.Context, c Collection, member Member) (repairPlan, bool) {
	link := filepath.Join(member.Path, ".git")
	info, err := os.Lstat(link)
	if err != nil || !info.IsDir() || member.Path != filepath.Join(c.Root, member.Name) || resolvedPath(member.Path) != member.Path {
		return repairPlan{}, false
	}
	m.mu.Lock()
	repo, root, identity := m.repos[member.RepositoryID], m.sourcesRoot, m.identity(member.RepositoryID)
	m.mu.Unlock()
	remote, err := m.git(ctx, member.Path, "config", "--get", "remote.origin.url")
	if err != nil || root == "" || gitidentity.GitHubName(remote) == "" || gitidentity.Repository(link, remote) != identity {
		return repairPlan{}, false
	}
	return repairPlan{MemberRepair: MemberRepair{Member: member.Name, Repository: repositoryLabel(repo), Reason: member.Name + ": convert its clone into a managed worktree, keeping its actual branch, commits, index, stashes and files. Its original Git directory is retained outside the workspace."}, repo: repo, clone: true}, true
}

// cloneRepairRecord is persisted before replacing .git. On restart an
// incomplete conversion rolls back; a durably completed one is kept. Both
// the recovery record and original Git store live outside the workspace.
type cloneRepairRecord struct {
	CollectionID              string
	Before, After             Member
	SourceBefore, SourceAfter Repository
	Backup, Staging, Admin    string
}

func (m *Manager) cloneRepairPath(id, name string) string {
	return filepath.Join(m.root, ".lazybox-collections", "repairs", id+"-"+name+".json")
}

// repairCloneMember owns the manager lock for the complete conversion. Source
// copies are private to this repair, avoiding branch/ref conflicts altogether.
func (m *Manager) repairCloneMember(ctx context.Context, id, name string, active func(string) bool) (result Collection, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.items[id]
	if m.closed || !ok || c.State != "ready" || c.OwnershipUncertain {
		return result, errors.New("workspace ownership must be settled before repairing a clone")
	}
	for _, owner := range c.OwnerExecutionIDs {
		if active == nil || active(owner) {
			return result, errors.New("end the workspace's active sessions before repairing a clone; its conversations are kept")
		}
	}
	c = clone(c)
	at := -1
	for i, member := range c.Members {
		if member.Name == name {
			at = i
		}
	}
	if at < 0 {
		return result, errors.New("repository is not a member of this workspace")
	}
	member := c.Members[at]
	old := m.repos[member.RepositoryID]
	gitdir := filepath.Join(member.Path, ".git")
	if err := m.cloneRepairPreflight(ctx, c, member); err != nil {
		return result, err
	}
	branch, err := m.git(ctx, member.Path, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		return result, errors.New("a detached clone needs a branch before repair")
	}
	head, err := m.git(ctx, member.Path, "rev-parse", "HEAD")
	if err != nil {
		return result, err
	}
	beforeStatus, err := m.git(ctx, member.Path, "status", "--porcelain=v1", "--untracked-files=all")
	if err != nil {
		return result, err
	}
	if _, err := m.git(ctx, member.Path, "cat-file", "-e", member.BaseCommit+"^{commit}"); err != nil {
		return result, errors.New("clone lacks the workspace's comparison base; nothing was changed")
	}
	source := old
	if resolvedPath(old.Path) != member.Path {
		if len(m.repos) >= 512 {
			return result, errors.New("repository library capacity reached; clone repair needs a retained source registration")
		}
		source.ID = "repair-" + randomSuffix()
		if _, exists := m.repos[source.ID]; exists {
			return result, errors.New("recovery registration already exists; retry repair")
		}
		source.Hidden = true
		source.Home, _ = m.home(old.ID)
	} else {
		// Moving a source used by another member would strand it. That is a
		// whole-source adoption, not a repair of this standalone member.
		for rid, common := range m.common {
			if rid != old.ID && common == gitdir {
				return result, errors.New("another registration uses this clone; repair refused")
			}
		}
		for _, other := range m.items {
			for _, entry := range other.Members {
				if (other.ID != id || entry.Name != name) && entry.CommonDir == gitdir {
					return result, errors.New("another workspace uses this clone as its source; repair refused")
				}
			}
		}
		if m.configured[old.ID] {
			return result, errors.New("the Runner configuration pins this source; repair refused")
		}
	}
	root, err := filepath.EvalSymlinks(m.sourcesRoot)
	if err != nil || Within(m.root, root) {
		return result, errors.New("a source folder outside workspaces is required for recovery")
	}
	parent := filepath.Join(root, source.ID+"-recovery-"+randomSuffix())
	if err := os.Mkdir(parent, 0700); err != nil {
		return result, err
	}
	durable := false
	defer func() {
		if !durable {
			_ = os.RemoveAll(parent)
		}
	}()
	source.Path = filepath.Join(parent, "source.git")
	source.Unavailable = ""
	// This copies unreachable/staged objects, reflogs, all stash entries,
	// refs and configuration too. Fetching branch tips alone loses those.
	if err := copyTree(gitdir, source.Path); err != nil {
		return result, err
	}
	if _, err := m.git(ctx, source.Path, "config", "core.bare", "true"); err != nil {
		return result, err
	}
	if err := writeOwnership(source.Path, source.Path, source); err != nil {
		return result, err
	}
	if err := sameRefs(ctx, m, gitdir, source.Path); err != nil {
		return result, err
	}
	staging := filepath.Join(parent, "checkout")
	if _, err := m.git(ctx, source.Path, "-c", "worktree.useRelativePaths=false", "worktree", "add", "--no-checkout", "--", staging, branch); err != nil {
		return result, err
	}
	admin, _, err := worktreeAdmin(staging, source.Path)
	if err != nil {
		return result, err
	}
	for _, pattern := range []string{"index", "sharedindex.*", "logs/HEAD"} {
		files, err := filepath.Glob(filepath.Join(gitdir, pattern))
		if err != nil {
			return result, err
		}
		for _, file := range files {
			rel, _ := filepath.Rel(gitdir, file)
			to := filepath.Join(admin, rel)
			if err := os.MkdirAll(filepath.Dir(to), 0700); err != nil {
				return result, err
			}
			if err := copyFile(file, to, 0600); err != nil {
				return result, err
			}
		}
	}
	next := member
	next.RepositoryID, next.CommonDir, next.Branch, next.Ready = source.ID, source.Path, branch, true
	txn := cloneRepairRecord{CollectionID: id, Before: member, After: next, SourceBefore: old, SourceAfter: source, Backup: filepath.Join(parent, "original.git"), Staging: staging, Admin: admin}
	manifest := m.cloneRepairPath(id, name)
	if err := syncRepairTree(parent); err != nil {
		return result, err
	}
	if err := syncRepairPath(root); err != nil {
		return result, err
	}
	// Once publication is attempted, retain the prepared source even if the
	// directory sync fails: a complete journal may already be visible.
	durable = true
	if err := writeCloneRepair(manifest, txn); err != nil {
		return result, err
	}
	committed := false
	defer func() {
		if err != nil && !committed {
			err = errors.Join(err, m.finishCloneRepair(context.WithoutCancel(ctx), manifest, txn, false))
		}
	}()
	if err = os.Rename(gitdir, txn.Backup); err != nil {
		return result, err
	}
	if err = syncRepairPath(member.Path); err != nil {
		return result, err
	}
	if err = syncRepairPath(parent); err != nil {
		return result, err
	}
	if err = os.Rename(filepath.Join(staging, ".git"), gitdir); err != nil {
		return result, err
	}
	if _, err = m.git(ctx, source.Path, "-c", "worktree.useRelativePaths=false", "worktree", "repair", "--", member.Path); err != nil {
		return result, err
	}
	if err = m.validate(ctx, next); err != nil {
		return result, err
	}
	if got, e := m.git(ctx, member.Path, "rev-parse", "HEAD"); e != nil || got != head {
		return result, errors.New("repair changed HEAD; restoring original clone")
	}
	if got, e := m.git(ctx, member.Path, "status", "--porcelain=v1", "--untracked-files=all"); e != nil || got != beforeStatus {
		return result, errors.New("repair changed the index or working status; restoring original clone")
	}
	if err = syncRepairTree(admin); err != nil {
		return result, err
	}
	if err = syncRepairPath(member.Path); err != nil {
		return result, err
	}
	if err = syncRepairPath(parent); err != nil {
		return result, err
	}
	if err = m.putRepairRepository(source, false); err != nil {
		return result, err
	}
	c.Members[at] = next
	if err = m.save(c); err != nil {
		return result, err
	}
	committed = true
	if err = m.finishCloneRepair(ctx, manifest, txn, true); err != nil {
		return result, err
	}
	return clone(c), nil
}

func (m *Manager) cloneRepairPreflight(ctx context.Context, c Collection, member Member) error {
	path := member.Path
	if path != filepath.Join(c.Root, member.Name) || resolvedPath(path) != path {
		return errors.New("workspace checkout moved or is a symlink")
	}
	gitdir := filepath.Join(path, ".git")
	info, err := os.Lstat(gitdir)
	if err != nil || !info.IsDir() {
		return errors.New("checkout is no longer a standalone clone")
	}
	common, commonErr := m.git(ctx, path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	top, topErr := m.git(ctx, path, "rev-parse", "--show-toplevel")
	if commonErr != nil || topErr != nil || resolvedPath(common) != gitdir || resolvedPath(top) != path {
		return errors.New("checkout does not own a standalone Git store; repair refused")
	}
	remote, _ := m.git(ctx, path, "config", "--get", "remote.origin.url")
	if gitidentity.GitHubName(remote) == "" || gitidentity.Repository(gitdir, remote) != m.identity(member.RepositoryID) {
		return errors.New("clone does not match the registered repository")
	}
	for _, key := range []string{"core.worktree", "extensions.worktreeConfig"} {
		if value, _ := m.git(ctx, path, "config", "--get", key); value != "" {
			return fmt.Errorf("clone uses %s; automatic repair is not supported", key)
		}
	}
	for _, name := range []string{"commondir", "worktrees", "modules", "objects/info/alternates", "rebase-apply", "rebase-merge", "sequencer", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_LOG"} {
		if _, err := os.Lstat(filepath.Join(gitdir, name)); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("clone contains %s; finish or resolve that Git state before repair", name)
		}
	}
	return filepath.Walk(gitdir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if (!info.IsDir() && !info.Mode().IsRegular()) || strings.HasSuffix(info.Name(), ".lock") {
			return fmt.Errorf("Git metadata contains a link or active lock at %s; repair refused", path)
		}
		return nil
	})
}

func writeCloneRepair(path string, record cloneRepairRecord) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err := syncRepairPath(filepath.Dir(filepath.Dir(path))); err != nil {
		return err
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return errors.New("clone repair already has a recovery journal")
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".repair-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// putRepairRepository is only used under the manager lock, with the recovery
// record already durable. In-memory state follows the persisted library.
func (m *Manager) putRepairRepository(repo Repository, remove bool) error {
	list := []Repository{}
	for _, r := range m.repos {
		if r.ID != repo.ID {
			list = append(list, r)
		}
	}
	if !remove {
		list = append(list, repo)
	}
	if err := m.saveRepositories(list); err != nil {
		return err
	}
	delete(m.repos, repo.ID)
	delete(m.common, repo.ID)
	if !remove {
		m.repos[repo.ID] = repo
		m.reopenLocked(context.Background(), repo.ID)
	}
	return nil
}

func (m *Manager) finishCloneRepair(ctx context.Context, manifest string, txn cloneRepairRecord, committed bool) error {
	c, ok := m.items[txn.CollectionID]
	if !ok {
		return errors.New("recovery workspace record is missing; original Git store retained at " + txn.Backup)
	}
	if !committed {
		link := filepath.Join(txn.Before.Path, ".git")
		if backup, err := os.Lstat(txn.Backup); err == nil {
			if !backup.IsDir() {
				return errors.New("repair backup is not a Git directory")
			}
			if data, e := os.ReadFile(link); e == nil {
				if strings.TrimSpace(string(data)) != "gitdir: "+txn.Admin {
					return errors.New("checkout changed during recovery; original Git store retained at " + txn.Backup)
				}
				if err := os.Remove(link); err != nil {
					return err
				}
			} else if !errors.Is(e, os.ErrNotExist) {
				return e
			}
			if err := os.Rename(txn.Backup, link); err != nil {
				return err
			}
			if err := syncRepairPath(txn.Before.Path); err != nil {
				return err
			}
			if err := syncRepairPath(filepath.Dir(txn.Backup)); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		} else if info, err := os.Lstat(link); err != nil || !info.IsDir() {
			return errors.New("original clone is missing during recovery")
		}

		if txn.SourceBefore.ID != txn.SourceAfter.ID {
			if err := m.putRepairRepository(txn.SourceAfter, true); err != nil {
				return err
			}
		} else if err := m.putRepairRepository(txn.SourceBefore, false); err != nil {
			return err
		}
		c = clone(c)
		for i, member := range c.Members {
			if member.Name == txn.Before.Name {
				c.Members[i] = txn.Before
			}
		}
		if err := m.save(c); err != nil {
			return err
		}
	}
	if err := os.Remove(manifest); err != nil {
		return err
	}
	if err := syncRepairPath(filepath.Dir(manifest)); err != nil {
		return err
	}
	_ = os.Remove(txn.Staging)
	return nil
}

// Called during Manager.New before any workspace is exposed to callers.
func (m *Manager) recoverCloneRepairs(ctx context.Context) error {
	paths, err := filepath.Glob(filepath.Join(m.root, ".lazybox-collections", "repairs", "*.json"))
	if err != nil {
		return err
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var txn cloneRepairRecord
		if err := json.Unmarshal(data, &txn); err != nil {
			return err
		}
		c, ok := m.items[txn.CollectionID]
		parent := filepath.Dir(txn.SourceAfter.Path)
		if !ok || !component.MatchString(txn.Before.Name) || path != m.cloneRepairPath(c.ID, txn.Before.Name) ||
			txn.Before.Path != filepath.Join(c.Root, txn.Before.Name) || txn.After.Path != txn.Before.Path ||
			resolvedPath(parent) != parent || Within(m.root, parent) ||
			!ownedCopy(txn.SourceAfter.Path, txn.SourceAfter.ID) || txn.After.CommonDir != txn.SourceAfter.Path ||
			txn.Backup != filepath.Join(parent, "original.git") || txn.Staging != filepath.Join(parent, "checkout") ||
			filepath.Dir(txn.Admin) != filepath.Join(txn.SourceAfter.Path, "worktrees") {
			return errors.New("clone repair recovery record does not match its workspace and owned source")
		}
		committed := false
		found := false
		for _, member := range c.Members {
			if member.Name != txn.Before.Name {
				continue
			}
			found = true
			if reflect.DeepEqual(member, txn.After) {
				source := m.repos[txn.SourceAfter.ID]
				if source.Path != txn.SourceAfter.Path || m.validate(ctx, member) != nil {
					return errors.New("committed clone repair needs inspection; original Git store retained at " + txn.Backup)
				}
				committed = true
			} else if !reflect.DeepEqual(member, txn.Before) {
				return errors.New("workspace changed during clone repair recovery")
			}
		}
		if !found {
			return errors.New("repair member disappeared from workspace")
		}
		if err := m.finishCloneRepair(ctx, path, txn, committed); err != nil {
			return err
		}
	}
	return nil
}

// Flush the new Git store before the journal authorizes replacing the original.
func syncRepairTree(root string) error {
	var dirs []string
	if err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			dirs = append(dirs, path)
			return nil
		}
		return syncRepairPath(path)
	}); err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := syncRepairPath(dirs[i]); err != nil {
			return err
		}
	}
	return nil
}

func syncRepairPath(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}
