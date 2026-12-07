package collections

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestLocalRepositoryWithoutRemoteOrGitHubPreservesCheckoutAndSurvivesRestart(t *testing.T) {
	repo := repoTest(t)
	gitTest(t, repo.Path, "config", "credential.helper", "fixture-never-run")
	before, err := os.ReadFile(filepath.Join(repo.Path, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(repo.Path, "source.txt"), []byte("uncommitted"), 0600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	m := newTest(t, root)
	added, err := m.AddLocalRepository(context.Background(), repo.Path, "api")
	if err != nil || added.Name != "api" || added.SourceURL != "" || added.GitHubID != 0 {
		t.Fatal(added, err)
	}
	if m.RepositoryIdentity(added.ID) != added.ID || m.RepositoryIdentity("unknown") != "" {
		t.Fatal("library identity does not match canonical Git identity")
	}
	// Repeated requests and symlink aliases keep the same logical repository.
	alias := filepath.Join(t.TempDir(), "alias")
	if err = os.Symlink(repo.Path, alias); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for n := 0; n < 5; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			next, err := m.AddLocalRepository(context.Background(), alias, "")
			if err != nil || next.ID != added.ID {
				t.Error(next, err)
			}
		}()
	}
	wg.Wait()
	if len(m.Repositories()) != 1 {
		t.Fatal("duplicate entries")
	}
	workspace, err := m.Create(context.Background(), "local-workspace", Spec{Name: "my-feature", Members: []MemberSpec{{RepositoryID: added.ID}}})
	if err != nil || workspace.State != "ready" || workspace.Members[0].Name != "api" {
		t.Fatal(workspace, err)
	}
	again, err := m.AddLocalRepository(context.Background(), workspace.Members[0].Path, "")
	if err != nil || again.ID != added.ID {
		t.Fatal("linked worktree duplicated repository", again, err)
	}
	if m.RepositoryIdentity(again.ID) != m.RepositoryIdentity(added.ID) {
		t.Fatal("worktree has a different Git identity")
	}
	after, err := os.ReadFile(filepath.Join(repo.Path, ".git", "config"))
	if err != nil || string(after) != string(before) {
		t.Fatal("Git config changed", err)
	}
	contents, err := os.ReadFile(filepath.Join(repo.Path, "source.txt"))
	if err != nil || string(contents) != "uncommitted" || gitTest(t, repo.Path, "branch", "--show-current") != "main" {
		t.Fatal("checkout changed", err)
	}
	if got := gitTest(t, repo.Path, "remote"); got != "" {
		t.Fatal("added a remote")
	}
	m.Close()
	m = newTest(t, root)
	if len(m.Repositories()) != 1 || m.Repositories()[0] != added || len(m.List()) != 1 {
		t.Fatal("registration did not survive restart")
	}
}

func TestLocalRepositoryValidationAndExistingRegistration(t *testing.T) {
	repo := repoTest(t)
	m := newTest(t, t.TempDir(), repo)
	existing, err := m.AddLocalRepository(context.Background(), repo.Path, "")
	if err != nil || existing.ID != repo.ID {
		t.Fatal(existing, err)
	}
	fresh := newTest(t, t.TempDir())
	nested := filepath.Join(repo.Path, "subfolder")
	os.Mkdir(nested, 0700)
	empty := t.TempDir()
	gitTest(t, empty, "init")
	for _, path := range []string{"relative", t.TempDir(), nested, filepath.Join(repo.Path, ".git"), empty} {
		if _, err := fresh.AddLocalRepository(context.Background(), path, ""); err == nil {
			t.Fatalf("accepted invalid path %q", path)
		}
	}
	if _, err := fresh.AddLocalRepository(context.Background(), repo.Path, "../escape"); err == nil {
		t.Fatal("accepted unsafe name")
	}
	if len(fresh.Repositories()) != 0 {
		t.Fatal("invalid attempts changed library")
	}
	fresh.Close()
	if _, err := fresh.AddLocalRepository(context.Background(), repo.Path, "api"); err == nil {
		t.Fatal("accepted closed manager")
	}
}

func TestGitHubRepositoryRegistrationUnifiesClonesAndPreservesWorkspace(t *testing.T) {
	first, second := repoTest(t), repoTest(t)
	gitTest(t, first.Path, "remote", "add", "origin", "git@github.com:Team/API.git")
	gitTest(t, second.Path, "remote", "add", "origin", "https://github.com/team/api.git")
	for _, repo := range []Repository{first, second} {
		gitTest(t, repo.Path, "update-ref", "refs/remotes/origin/main", "HEAD")
	}
	root := t.TempDir()
	m := newTest(t, root)
	one, err := m.AddLocalRepository(context.Background(), first.Path, "")
	if err != nil || one.Name != "api" || one.SourceURL != "https://github.com/team/api" || m.RepositoryIdentity(one.ID) != "github:team/api" {
		t.Fatal(one, err)
	}
	two, err := m.AddLocalRepository(context.Background(), second.Path, "")
	if err != nil || two != one || len(m.Repositories()) != 1 {
		t.Fatal("clone registered twice", two, err)
	}
	imported, err := m.RegisterRepository(context.Background(), Repository{ID: "github-42", Name: "api", Path: second.Path, SourceURL: "https://github.com/team/api", GitHubID: 42})
	if err != nil || imported != one {
		t.Fatal("GitHub import duplicated local source", imported, err)
	}
	c, err := m.Create(context.Background(), "logical-repo-workspace", Spec{Name: "my-feature", Members: []MemberSpec{{RepositoryID: one.ID}}})
	if err != nil || c.Members[0].Name != "api" {
		t.Fatal(c, err)
	}
	m.Close()
	m = newTest(t, root)
	if len(m.Repositories()) != 1 || m.Repositories()[0] != one || len(m.List()) != 1 {
		t.Fatal("identity or workspace lost across restart")
	}
}

// Removing a GitHub repository hides its entry; its workspaces still name the
// removed clone's Git directory. Adding the repository again from another
// clone must not take over that entry, or those workspaces cannot be deleted.
func TestReaddingRemovedGitHubRepositoryFromAnotherCloneKeepsItsWorkspaces(t *testing.T) {
	ctx := context.Background()
	first, second := repoTest(t), repoTest(t)
	for _, repo := range []Repository{first, second} {
		gitTest(t, repo.Path, "remote", "add", "origin", "https://github.com/team/api.git")
		gitTest(t, repo.Path, "update-ref", "refs/remotes/origin/main", "HEAD")
	}
	root := t.TempDir()
	m := newTest(t, root)
	one, err := m.AddLocalRepository(ctx, first.Path, "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := m.Create(ctx, "from-first-clone", Spec{Name: "feature", Members: []MemberSpec{{RepositoryID: one.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = m.RemoveRepository(one.ID); err != nil {
		t.Fatal(err)
	}
	two, err := m.AddLocalRepository(ctx, second.Path, "")
	if err != nil {
		t.Fatal(err)
	}
	if two.ID == one.ID {
		t.Fatal("another clone took over the removed repository's entry")
	}
	if hidden, ok := m.Repository(one.ID); !ok || !hidden.Hidden || hidden.Path != one.Path {
		t.Fatalf("removed entry changed: %+v", hidden)
	}
	if list := m.Repositories(); len(list) != 1 || list[0].ID != two.ID {
		t.Fatalf("library = %+v", list)
	}
	again, err := m.AddLocalRepository(ctx, second.Path, "")
	if err != nil || again != two {
		t.Fatal("re-adding the same clone was not idempotent", again, err)
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	m = newTest(t, root)
	inactive := func(string) bool { return false }
	if _, err = m.BeginDeletion(ctx, c.ID, c.Name, false, false, false, inactive); err != nil {
		t.Fatal(err)
	}
	if _, err = m.FinishDeletion(ctx, c.ID, false, inactive); err != nil {
		t.Fatal("workspace from the removed clone stranded", err)
	}
}

// A registered repository whose folder is gone (moved, deleted, unmounted),
// hidden or not, configured or added later, must not stop the Runner.
func TestMissingRepositoryFoldersAreUnavailableNotFatal(t *testing.T) {
	ctx := context.Background()
	configured, added, hidden, kept := repoTest(t), repoTest(t), repoTest(t), repoTest(t)
	configured.ID, kept.ID = "configured", "kept"
	root := t.TempDir()
	m := newTest(t, root, configured, kept)
	addedRepo, err := m.AddLocalRepository(ctx, added.Path, "added")
	if err != nil {
		t.Fatal(err)
	}
	hiddenRepo, err := m.AddLocalRepository(ctx, hidden.Path, "hidden")
	if err != nil {
		t.Fatal(err)
	}
	if err = m.RemoveRepository(hiddenRepo.ID); err != nil {
		t.Fatal(err)
	}
	c, err := m.Create(ctx, "survivor", specTest(kept.ID))
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{configured.Path, added.Path, hidden.Path} {
		if err = os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
	}
	m = newTest(t, root, configured, kept)
	for _, id := range []string{configured.ID, addedRepo.ID, hiddenRepo.ID} {
		if r, ok := m.Repository(id); !ok || r.Unavailable == "" {
			t.Fatalf("%s: %+v, want an unavailable entry", id, r)
		}
		if _, err = m.Create(ctx, "from-"+id, specTest(id)); err == nil || !strings.Contains(err.Error(), "unavailable") {
			t.Fatalf("%s: created a workspace from a missing folder: %v", id, err)
		}
	}
	if got, err := m.Get(c.ID); err != nil || got.State != "ready" {
		t.Fatal("other workspace lost", got, err)
	}
	if _, err = m.Create(ctx, "still-works", specTest(kept.ID)); err != nil {
		t.Fatal(err)
	}
	if len(m.Repositories()) != 3 {
		t.Fatalf("library = %+v", m.Repositories())
	}
}

// A source folder missing when the Runner started and restored afterwards
// (put back, re-cloned) serves its workspaces again without a Runner restart:
// sessions attach, new workspaces start from it, its workspaces delete and its
// branches can be removed. Another repository put at that path is refused.
func TestRestoredRepositoryFolderServesItsWorkspacesWithoutRestart(t *testing.T) {
	ctx := context.Background()
	inactive := func(string) bool { return false }
	// start leaves a Runner that started while the repository's folder was away.
	start := func(t *testing.T) (*Manager, Repository, Collection, string) {
		repo := repoTest(t)
		root := t.TempDir()
		m := newTest(t, root, repo)
		c, err := m.Create(ctx, "survivor", specTest(repo.ID))
		if err != nil {
			t.Fatal(err)
		}
		if err = m.Close(); err != nil {
			t.Fatal(err)
		}
		away := repo.Path + ".away"
		if err = os.Rename(repo.Path, away); err != nil {
			t.Fatal(err)
		}
		m = newTest(t, root, repo)
		if r, _ := m.Repository(repo.ID); r.Unavailable == "" {
			t.Fatal("a missing folder should be unavailable at start")
		}
		if _, err = m.Acquire(ctx, c.ID, "before", inactive); err == nil {
			t.Fatal("attached to a workspace whose source is missing")
		}
		return m, repo, c, away
	}
	restore := func(t *testing.T, away, path string) {
		if err := os.Rename(away, path); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("attach", func(t *testing.T) {
		m, repo, c, away := start(t)
		restore(t, away, repo.Path)
		if _, err := m.Acquire(ctx, c.ID, "after", inactive); err != nil {
			t.Fatalf("restored source still refused: %v", err)
		}
		if r, _ := m.Repository(repo.ID); r.Unavailable != "" {
			t.Fatalf("restored source still unavailable: %s", r.Unavailable)
		}
	})
	t.Run("create", func(t *testing.T) {
		m, repo, _, away := start(t)
		restore(t, away, repo.Path)
		if _, err := m.Create(ctx, "fresh", specTest(repo.ID)); err != nil {
			t.Fatalf("new workspace from the restored source: %v", err)
		}
	})
	t.Run("delete", func(t *testing.T) {
		m, repo, c, away := start(t)
		restore(t, away, repo.Path)
		preview, err := m.PreviewDeletion(ctx, c.ID, inactive)
		if err != nil {
			t.Fatal(err)
		}
		if len(preview.Dirty) != 0 || len(preview.Repairs) != 0 {
			t.Fatalf("a clean workspace of a restored source needs nothing: %+v", preview)
		}
		if _, err = m.BeginDeletion(ctx, c.ID, c.Name, false, false, false, inactive); err != nil {
			t.Fatal(err)
		}
		if _, err = m.FinishDeletion(ctx, c.ID, false, inactive); err != nil {
			t.Fatal(err)
		}
		if list := gitTest(t, repo.Path, "worktree", "list", "--porcelain"); strings.Contains(list, c.Members[0].Path) {
			t.Fatalf("the restored source still records the deleted checkout: %s", list)
		}
	})
	t.Run("delete branch", func(t *testing.T) {
		m, repo, _, away := start(t)
		restore(t, away, repo.Path)
		gitTest(t, repo.Path, "branch", "merged")
		if err := m.DeleteLocalBranch(ctx, repo.ID, "merged"); err != nil {
			t.Fatalf("branch of the restored source: %v", err)
		}
	})
	t.Run("another repository at the path", func(t *testing.T) {
		m, repo, c, _ := start(t)
		other := repoTest(t)
		if err := os.Rename(other.Path, repo.Path); err != nil {
			t.Fatal(err)
		}
		// Same path, so the same Git directory path: the worktree check refuses it.
		if _, err := m.Acquire(ctx, c.ID, "after", inactive); err == nil {
			t.Fatalf("attached a workspace to another repository: %v", err)
		}
	})
}

// A GitHub repository whose folder was moved is unavailable after a restart;
// adding it at its new path registers the working clone, not the unavailable
// entry, and that entry stays (hidden) for the workspaces made from it.
func TestMovedRepositoryAddedAtItsNewPathIsUsable(t *testing.T) {
	ctx := context.Background()
	repo := repoTest(t)
	gitTest(t, repo.Path, "remote", "add", "origin", "https://github.com/team/api.git")
	gitTest(t, repo.Path, "update-ref", "refs/remotes/origin/main", "HEAD")
	root := t.TempDir()
	m := newTest(t, root)
	old, err := m.AddLocalRepository(ctx, repo.Path, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(t.TempDir(), "api")
	if err = os.Rename(repo.Path, moved); err != nil {
		t.Fatal(err)
	}
	m = newTest(t, root)
	if r, _ := m.Repository(old.ID); r.Unavailable == "" {
		t.Fatal("moved repository not unavailable")
	}
	added, err := m.AddLocalRepository(ctx, moved, "")
	if err != nil {
		t.Fatal(err)
	}
	canonical, _ := filepath.EvalSymlinks(moved)
	if added.Unavailable != "" || added.Path != canonical || added.ID == old.ID {
		t.Fatalf("added %+v, want the working clone under its own ID", added)
	}
	if list := m.Repositories(); len(list) != 1 || list[0].ID != added.ID {
		t.Fatalf("library = %+v", list)
	}
	if hidden, ok := m.Repository(old.ID); !ok || !hidden.Hidden {
		t.Fatalf("unavailable entry = %+v, want it kept hidden", hidden)
	}
	if _, err = m.Create(ctx, "after-move", Spec{Name: "after-move", Members: []MemberSpec{{RepositoryID: added.ID}}}); err != nil {
		t.Fatal(err)
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	m = newTest(t, root)
	if list := m.Repositories(); len(list) != 1 || list[0].ID != added.ID || list[0].Unavailable != "" {
		t.Fatalf("after restart: %+v", list)
	}
}

// The same folder back at the same path is the same registration again.
func TestRepositoryFolderBackAtItsPathIsRevivedInPlace(t *testing.T) {
	ctx := context.Background()
	repo := repoTest(t)
	root := t.TempDir()
	m := newTest(t, root)
	old, err := m.AddLocalRepository(ctx, repo.Path, "api")
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	aside := repo.Path + "-aside"
	if err = os.Rename(repo.Path, aside); err != nil {
		t.Fatal(err)
	}
	m = newTest(t, root)
	if err = os.Rename(aside, repo.Path); err != nil {
		t.Fatal(err)
	}
	again, err := m.AddLocalRepository(ctx, repo.Path, "api")
	if err != nil || again.ID != old.ID || again.Unavailable != "" {
		t.Fatalf("revived %+v, %v", again, err)
	}
	if _, err = m.Create(ctx, "revived", specTest(old.ID)); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyGitHubAliasesStayResolvableButListOnce(t *testing.T) {
	first, second := repoTest(t), repoTest(t)
	first.ID, second.ID = "old-one", "old-two"
	gitTest(t, first.Path, "remote", "add", "origin", "https://github.com/team/api.git")
	gitTest(t, second.Path, "remote", "add", "origin", "git@github.com:team/api.git")
	for _, repo := range []Repository{first, second} {
		gitTest(t, repo.Path, "update-ref", "refs/remotes/origin/main", "HEAD")
	}
	m := newTest(t, t.TempDir(), first, second)
	if len(m.Repositories()) != 1 || m.RepositoryIdentity(first.ID) != m.RepositoryIdentity(second.ID) {
		t.Fatal("legacy aliases exposed as different repositories")
	}
	for _, r := range []Repository{first, second} {
		c, err := m.Create(context.Background(), r.ID, Spec{Name: r.ID, Members: []MemberSpec{{RepositoryID: r.ID}}})
		if err != nil || c.State != "ready" {
			t.Fatal("legacy workspace reference broken", c, err)
		}
	}
}

func TestRemoveLibraryRepositoryKeepsWorktreeAndSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	repo := repoTest(t)
	root := t.TempDir()
	m := newTest(t, root, repo)
	c, err := m.Create(ctx, "existing-worktree", specTest(repo.ID))
	if err != nil {
		t.Fatal(err)
	}
	if err = m.RemoveRepository(repo.ID); err != nil {
		t.Fatal(err)
	}
	if len(m.Repositories()) != 0 {
		t.Fatal("still listed")
	}
	if _, err = os.Stat(filepath.Join(c.Members[0].Path, "source.txt")); err != nil {
		t.Fatal("worktree damaged", err)
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	m = newTest(t, root, repo)
	if len(m.Repositories()) != 0 {
		t.Fatal("configured entry reappeared")
	}
	if _, err = m.BeginDeletion(ctx, c.ID, c.Name, false, false, false, func(string) bool { return false }); err != nil {
		t.Fatal(err)
	}
	if _, err = m.FinishDeletion(ctx, c.ID, false, func(string) bool { return false }); err != nil {
		t.Fatal("hidden source broke cleanup", err)
	}
	if _, err = os.Stat(filepath.Join(repo.Path, "source.txt")); err != nil {
		t.Fatal("source deleted", err)
	}
	if _, err = m.RegisterRepository(ctx, repo); err != nil {
		t.Fatal("cannot explicitly re-add", err)
	}
	if len(m.Repositories()) != 1 {
		t.Fatal("re-add not listed")
	}
}
