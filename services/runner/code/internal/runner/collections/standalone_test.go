package collections

import (
	"context"
	"fmt"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitpublish"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func standaloneFixture(t *testing.T, sourceInside bool) (*Manager, Collection, Repository) {
	t.Helper()
	ctx := context.Background()
	source := repoTest(t)
	source.SourceURL = "https://github.com/acme/clone-repair"
	gitTest(t, source.Path, "remote", "add", "origin", source.SourceURL)
	gitTest(t, source.Path, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitTest(t, source.Path, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	m := newTest(t, t.TempDir())
	m.SetSourcesRoot(t.TempDir())
	registered, err := m.RegisterRepository(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	source = registered
	c, err := m.Create(ctx, "clone", specTest(source.ID))
	if err != nil {
		t.Fatal(err)
	}
	member := c.Members[0]
	gitTest(t, source.Path, "worktree", "remove", "--force", member.Path)
	gitTest(t, source.Path, "clone", "--no-hardlinks", "--quiet", source.Path, member.Path)
	gitTest(t, member.Path, "remote", "set-url", "origin", source.SourceURL)
	gitTest(t, member.Path, "checkout", "-b", "actual-work")
	commitFileTest(t, member.Path, "unpushed.txt", "unpublished commit")
	if sourceInside {
		source.Path = member.Path
		m.repos[source.ID] = source
		m.common[source.ID] = filepath.Join(member.Path, ".git")
		if err := m.saveRepositories([]Repository{source}); err != nil {
			t.Fatal(err)
		}
		c.Members[0].CommonDir = filepath.Join(member.Path, ".git")
	}
	c.Members[0].Ready = false
	if err := m.save(c); err != nil {
		t.Fatal(err)
	}
	return m, c, source
}

func TestStandaloneClonesAreUsableWithoutConversion(t *testing.T) {
	for _, inside := range []bool{true, false} {
		t.Run(fmt.Sprint(inside), func(t *testing.T) {
			ctx := context.Background()
			m, c, source := standaloneFixture(t, inside)
			member := c.Members[0]
			write := func(name, text string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(member.Path, name), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("source.txt", "stash")
			gitTest(t, member.Path, "stash", "push", "-m", "kept")
			write("source.txt", "staged")
			gitTest(t, member.Path, "add", "source.txt")
			write("source.txt", "unstaged")
			write("untracked.txt", "keep")
			status := gitTest(t, member.Path, "status", "--porcelain")
			index, err := os.ReadFile(filepath.Join(member.Path, ".git", "index"))
			if err != nil {
				t.Fatal(err)
			}
			head := gitTest(t, member.Path, "rev-parse", "HEAD")
			if err := m.validate(ctx, member); err == nil {
				t.Fatal("fixture does not reproduce old refusal")
			}
			// Inspection works before background health has had a chance to run.
			if _, err := m.InspectionPath(ctx, c.ID, member.Name); err != nil {
				t.Fatal(err)
			}
			if _, err := m.Acquire(ctx, c.ID, "session", func(string) bool { return true }); err != nil {
				t.Fatal(err)
			}
			health, err := m.CheckHealth(ctx, c.ID)
			if err != nil || len(health) != 1 || health[0].State != Healthy {
				t.Fatalf("health %+v %v", health, err)
			}
			got, _ := m.Get(c.ID)
			actual := got.Members[0]
			if !actual.Standalone || !actual.Ready || actual.Branch != "actual-work" || actual.CommonDir != filepath.Join(member.Path, ".git") {
				t.Fatalf("member %+v", actual)
			}
			if m.repos[source.ID].Path != source.Path {
				t.Fatal("canonical source changed")
			}
			if info, err := os.Lstat(filepath.Join(member.Path, ".git")); err != nil || !info.IsDir() {
				t.Fatal("clone converted")
			}
			after, err := os.ReadFile(filepath.Join(member.Path, ".git", "index"))
			if err != nil || string(after) != string(index) {
				t.Fatal("index changed")
			}
			if gitTest(t, member.Path, "rev-parse", "HEAD") != head || gitTest(t, member.Path, "status", "--porcelain") != status || !strings.Contains(gitTest(t, member.Path, "stash", "list"), "kept") {
				t.Fatal("Git state changed")
			}
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			reopened := newTest(t, m.root)
			restored, _ := reopened.Get(c.ID)
			if !reflect.DeepEqual(restored.Members, got.Members) {
				t.Fatal("restart lost metadata")
			}
			if _, err := reopened.InspectionPath(ctx, c.ID, member.Name); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStandaloneStartupAndDetachedOrRebasingCheckout(t *testing.T) {
	for _, state := range []string{"detached", "rebase"} {
		t.Run(state, func(t *testing.T) {
			m, c, _ := standaloneFixture(t, false)
			member := c.Members[0]
			gitTest(t, member.Path, "checkout", "--detach", "HEAD")
			if state == "rebase" {
				if err := os.Mkdir(filepath.Join(member.Path, ".git", "rebase-merge"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			head := gitTest(t, member.Path, "rev-parse", "HEAD")
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			reopened := newTest(t, m.root)
			if _, err := reopened.Acquire(context.Background(), c.ID, "new-session", func(string) bool { return false }); err != nil {
				t.Fatal(err)
			}
			if gitTest(t, member.Path, "rev-parse", "HEAD") != head {
				t.Fatal("HEAD changed")
			}
		})
	}
}

func TestStandaloneRejectsWrongIdentityAndExternalGitStore(t *testing.T) {
	for _, state := range []string{"wrong-origin", "redirect", "symlink", "changed-after-acceptance"} {
		t.Run(state, func(t *testing.T) {
			m, c, source := standaloneFixture(t, false)
			member := c.Members[0]
			ctx := context.Background()
			if state == "changed-after-acceptance" {
				if _, err := m.InspectionPath(ctx, c.ID, member.Name); err != nil {
					t.Fatal(err)
				}
			}
			switch state {
			case "wrong-origin", "changed-after-acceptance":
				gitTest(t, member.Path, "remote", "set-url", "origin", "https://github.com/other/unrelated")
			case "redirect":
				if err := os.WriteFile(filepath.Join(member.Path, ".git", "commondir"), []byte(filepath.Join(source.Path, ".git")), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				old := filepath.Join(member.Path, ".git")
				if err := os.Rename(old, old+"-outside"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(old+"-outside", old); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := m.Acquire(ctx, c.ID, "new-session", func(string) bool { return false }); err == nil {
				t.Fatal("invalid clone accepted")
			}
		})
	}
}

func TestStandaloneDeletionStillRequiresDiscardAndProtectsDependents(t *testing.T) {
	m, c, _ := standaloneFixture(t, true)
	ctx := context.Background()
	member := c.Members[0]
	if _, err := m.InspectionPath(ctx, c.ID, member.Name); err != nil {
		t.Fatal(err)
	}
	preview, err := m.PreviewDeletion(ctx, c.ID, func(string) bool { return false })
	if err != nil || len(preview.Dirty) != 1 || !strings.Contains(preview.DiscardReasons[0], "commit") {
		t.Fatalf("preview %+v %v", preview, err)
	}
	if _, err := m.BeginDeletion(ctx, c.ID, c.Name, false, false, false, func(string) bool { return false }); err == nil {
		t.Fatal("clone disposed without discard consent")
	}
	if _, err := m.RemoveRepositoryMember(ctx, c.ID, member.Name, func(string) bool { return false }, nil); err == nil {
		t.Fatal("member removal lost history")
	}
	other := filepath.Join(t.TempDir(), "linked")
	gitTest(t, member.Path, "worktree", "add", "-b", "dependent", other, "HEAD")
	preview, err = m.PreviewDeletion(ctx, c.ID, func(string) bool { return false })
	if err != nil || !strings.Contains(preview.Blocked, "depend") {
		t.Fatalf("dependent checkout not protected: %+v %v", preview, err)
	}
}

func TestStandaloneCheckpointForkSurvivesSourceWorkspaceDeletion(t *testing.T) {
	m, c, source := standaloneFixture(t, false)
	ctx := context.Background()
	member := c.Members[0]
	tip := gitTest(t, member.Path, "rev-parse", "HEAD")
	id, err := m.CheckpointSource(ctx, c.ID, member.Name, tip)
	if err != nil {
		t.Fatal(err)
	}
	child, err := m.Create(ctx, "fork", Spec{Name: "fork", Members: []MemberSpec{{Name: member.Name, RepositoryID: id, BaseRef: tip}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (gitpublish.Git{}).Origin(ctx, child.Members[0].Path); err != nil {
		t.Fatal(err)
	}
	if branch, err := (gitpublish.Git{}).DefaultBranch(ctx, child.Members[0].Path); err != nil || branch != "main" {
		t.Fatalf("default %s %v", branch, err)
	}
	if gitTest(t, child.Members[0].Path, "remote", "get-url", "origin") != source.SourceURL {
		t.Fatal("fork lost GitHub remote")
	}
	if gitTest(t, child.Members[0].Path, "rev-parse", "origin/main") != c.Members[0].BaseCommit {
		t.Fatal("fork lost origin base")
	}
	if m.repos[source.ID].Path != source.Path {
		t.Fatal("home source changed")
	}
	if id2, err := m.CheckpointSource(ctx, c.ID, member.Name, tip); err != nil || id2 != id {
		t.Fatalf("repeat source %s %v", id2, err)
	}
	if _, err := m.BeginDeletion(ctx, c.ID, c.Name, true, false, false, func(string) bool { return false }); err != nil {
		t.Fatal(err)
	}
	if _, err := m.FinishDeletion(ctx, c.ID, true, func(string) bool { return false }); err != nil {
		t.Fatal(err)
	}
	if gitTest(t, child.Members[0].Path, "rev-parse", "HEAD") != tip {
		t.Fatal("fork lost retained checkpoint")
	}
	if _, err := m.Acquire(ctx, child.ID, "fork-session", func(string) bool { return false }); err != nil {
		t.Fatal(err)
	}
}

func TestStandaloneEnsureAndAddKeepExistingClone(t *testing.T) {
	ctx := context.Background()
	m, c, source := standaloneFixture(t, false)
	if _, err := m.EnsureRepositories(ctx, c.ID, "ensure", []MemberSpec{{Name: c.Members[0].Name, RepositoryID: source.ID}}); err != nil {
		t.Fatal(err)
	}
	other := repoTest(t)
	other.ID = "second"
	if _, err := m.RegisterRepository(ctx, other); err != nil {
		t.Fatal(err)
	}
	updated, err := m.EnsureRepositories(ctx, c.ID, "add", []MemberSpec{{Name: "second", RepositoryID: other.ID}})
	if err != nil || len(updated.Members) != 2 {
		t.Fatalf("add %+v %v", updated, err)
	}
	if !updated.Members[0].Standalone {
		t.Fatal("existing clone replaced")
	}
}

func TestStandaloneRelocationPreservesClone(t *testing.T) {
	m, c, _ := standaloneFixture(t, false)
	ctx := context.Background()
	if _, err := m.InspectionPath(ctx, c.ID, c.Members[0].Name); err != nil {
		t.Fatal(err)
	}
	old := m.root
	next := filepath.Join(t.TempDir(), "moved")
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(old, next); err != nil {
		t.Fatal(err)
	}
	next, _ = filepath.EvalSymlinks(next)
	result, err := Relocate(ctx, next, func(path string) string {
		if Within(old, path) {
			relative, _ := filepath.Rel(old, path)
			return filepath.Join(next, relative)
		}
		return path
	})
	if err != nil || len(result.Problems) > 0 {
		t.Fatalf("relocate %+v %v", result, err)
	}
	reopened := newTest(t, next)
	if _, err := reopened.Acquire(ctx, c.ID, "after-move", func(string) bool { return false }); err != nil {
		t.Fatal(err)
	}
}

func TestStandaloneCheckpointForkPreservesLocalOrigin(t *testing.T) {
	m, c, source := standaloneFixture(t, true)
	ctx := context.Background()
	member := c.Members[0]
	remote := filepath.Join(t.TempDir(), "remote.git")
	gitTest(t, member.Path, "clone", "--bare", "--quiet", member.Path, remote)
	relative, _ := filepath.Rel(member.Path, remote)
	gitTest(t, member.Path, "remote", "set-url", "origin", relative)
	source.SourceURL = ""
	m.repos[source.ID] = source
	if err := m.saveRepositories([]Repository{source}); err != nil {
		t.Fatal(err)
	}
	tip := gitTest(t, member.Path, "rev-parse", "HEAD")
	id, err := m.CheckpointSource(ctx, c.ID, member.Name, tip)
	if err != nil {
		t.Fatal(err)
	}
	child, err := m.Create(ctx, "local-fork", Spec{Name: "local fork", Members: []MemberSpec{{Name: member.Name, RepositoryID: id, BaseRef: tip}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (gitpublish.Git{}).Origin(ctx, child.Members[0].Path); err != nil {
		t.Fatal(err)
	}
	gitTest(t, child.Members[0].Path, "push", "origin", "HEAD:refs/heads/fork-published")
	if gitTest(t, remote, "rev-parse", "fork-published") != tip {
		t.Fatal("fork could not publish")
	}
}

func TestStandaloneCheckpointSourceRetriesFailedPreparation(t *testing.T) {
	m, c, _ := standaloneFixture(t, false)
	ctx := context.Background()
	member := c.Members[0]
	tip := gitTest(t, member.Path, "rev-parse", "HEAD")
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	wrapper := t.TempDir()
	sentinel := filepath.Join(wrapper, "fail-once")
	if err := os.WriteFile(sentinel, nil, 0600); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
"$CHECKPOINT_TEST_GIT" "$@"
result=$?
if [ "$result" = 0 ] && [ "$3" = init ] && [ -f "$CHECKPOINT_TEST_SENTINEL" ]; then
 rm "$CHECKPOINT_TEST_SENTINEL"
 exit 1
fi
exit "$result"
`
	if err := os.WriteFile(filepath.Join(wrapper, "git"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHECKPOINT_TEST_GIT", realGit)
	t.Setenv("CHECKPOINT_TEST_SENTINEL", sentinel)
	t.Setenv("PATH", wrapper+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := m.CheckpointSource(ctx, c.ID, member.Name, tip); err == nil {
		t.Fatal("injected preparation failure not observed")
	}
	if _, err := m.CheckpointSource(ctx, c.ID, member.Name, tip); err != nil {
		t.Fatal("retry after preparation failure", err)
	}
}
