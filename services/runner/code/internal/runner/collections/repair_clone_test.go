package collections

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func cloneRepairFixture(t *testing.T, sourceInside bool) (*Manager, Collection, Repository) {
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
		if err := m.putRepairRepository(source, false); err != nil {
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

func TestRepairStandaloneClonePreservesHistoryAndWorkingState(t *testing.T) {
	for _, inside := range []bool{true, false} {
		t.Run(map[bool]string{true: "source-in-workspace", false: "separate-home"}[inside], func(t *testing.T) {
			ctx := context.Background()
			m, c, source := cloneRepairFixture(t, inside)
			member := c.Members[0]
			write := func(name, text string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(member.Path, name), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			for _, text := range []string{"first stash", "second stash"} {
				write("source.txt", text)
				gitTest(t, member.Path, "stash", "push", "-m", text)
			}
			write("source.txt", "staged")
			gitTest(t, member.Path, "add", "source.txt")
			write("source.txt", "unstaged")
			write("untracked.txt", "keep me")
			write(".gitignore", "ignored.txt\n")
			write("ignored.txt", "also keep me")
			before := gitTest(t, member.Path, "status", "--porcelain=v1", "--untracked-files=all")
			head := gitTest(t, member.Path, "rev-parse", "HEAD")
			stashes := gitTest(t, member.Path, "stash", "list", "--format=%H %gs")
			staged := gitTest(t, member.Path, "diff", "--cached")
			homeHead := gitTest(t, source.Path, "rev-parse", "HEAD")
			if err := m.validate(ctx, member); err == nil {
				t.Fatal("fixture must reproduce blocked workspace")
			}
			health, err := m.CheckHealth(ctx, c.ID)
			if err != nil || len(health) != 1 || !health[0].Repairable {
				t.Fatalf("health: %+v %v", health, err)
			}
			preview, err := m.PreviewDeletion(ctx, c.ID, func(string) bool { return false })
			if err != nil || len(preview.Repairs) != 1 {
				t.Fatalf("preview: %+v %v", preview, err)
			}
			repaired, err := m.RepairMember(ctx, c.ID, member.Name, false)
			if err != nil {
				t.Fatal(err)
			}
			got := repaired.Members[0]
			if got.Branch != "actual-work" || !got.Ready || got.BaseCommit != member.BaseCommit {
				t.Fatalf("incorrect member: %+v", got)
			}
			if !inside && (got.RepositoryID == source.ID || m.repos[source.ID].Path != source.Path) {
				t.Fatal("canonical home registration changed")
			}
			if inside && got.RepositoryID != source.ID {
				t.Fatal("original registration was not retained")
			}
			if err := m.validate(ctx, got); err != nil {
				t.Fatal(err)
			}
			for _, check := range []struct {
				args []string
				want string
			}{
				{[]string{"status", "--porcelain=v1", "--untracked-files=all"}, before},
				{[]string{"rev-parse", "HEAD"}, head},
				{[]string{"stash", "list", "--format=%H %gs"}, stashes},
				{[]string{"diff", "--cached"}, staged},
			} {
				if actual := gitTest(t, got.Path, check.args...); actual != check.want {
					t.Fatalf("%v changed: %q != %q", check.args, actual, check.want)
				}
			}
			if !inside && gitTest(t, source.Path, "rev-parse", "HEAD") != homeHead {
				t.Fatal("home changed")
			}
			if data, err := os.ReadFile(filepath.Join(got.Path, "ignored.txt")); err != nil || string(data) != "also keep me" {
				t.Fatal("ignored file lost")
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(got.CommonDir), "original.git", "HEAD")); err != nil {
				t.Fatal("original Git backup missing", err)
			}
			if _, err := m.RepairMember(ctx, c.ID, member.Name, false); err != nil {
				t.Fatal("repeat repair:", err)
			}
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			reopened := newTest(t, m.root)
			if err := reopened.validate(ctx, got); err != nil {
				t.Fatal("restart:", err)
			}
			if _, err := reopened.Acquire(ctx, c.ID, "new-session", func(string) bool { return false }); err != nil {
				t.Fatal("still blocked:", err)
			}
		})
	}
}

func TestCloneRepairRefusesActiveOwnersAndUnsafeMetadata(t *testing.T) {
	for _, state := range []string{"owner", "lock", "alternates", "rebase", "symlink"} {
		t.Run(state, func(t *testing.T) {
			m, c, _ := cloneRepairFixture(t, false)
			member := c.Members[0]
			gitdir := filepath.Join(member.Path, ".git")
			switch state {
			case "owner":
				c.OwnerExecutionIDs = []string{"active"}
				c.syncOwners()
				if err := m.save(c); err != nil {
					t.Fatal(err)
				}
			case "lock":
				if err := os.WriteFile(filepath.Join(gitdir, "index.lock"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "alternates":
				if err := os.WriteFile(filepath.Join(gitdir, "objects/info/alternates"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "rebase":
				if err := os.Mkdir(filepath.Join(gitdir, "rebase-merge"), 0700); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Symlink("HEAD", filepath.Join(gitdir, "unsafe")); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := m.RepairMember(context.Background(), c.ID, member.Name, false, func(string) bool { return true }); err == nil {
				t.Fatal("unsafe repair accepted")
			}
			if info, err := os.Stat(gitdir); err != nil || !info.IsDir() {
				t.Fatal("original clone changed")
			}
		})
	}
}

// Each case reconstructs a durable interruption point of the same transaction.
// Restart must either keep the complete commit or restore the original clone.
func TestCloneRepairRecoveryAtEachCommitBoundary(t *testing.T) {
	for _, inside := range []bool{false, true} {
		for _, phase := range []string{"prepared", "original-moved", "linked", "source-saved", "committed"} {
			t.Run(fmt.Sprintf("sourceInside=%v/%s", inside, phase), func(t *testing.T) {
				ctx := context.Background()
				m, before, source := cloneRepairFixture(t, inside)
				repaired, err := m.RepairMember(ctx, before.ID, before.Members[0].Name, false)
				if err != nil {
					t.Fatal(err)
				}
				after := repaired.Members[0]
				parent := filepath.Dir(after.CommonDir)
				admin, _, err := worktreeAdmin(after.Path, after.CommonDir)
				if err != nil {
					t.Fatal(err)
				}
				txn := cloneRepairRecord{CollectionID: before.ID, Before: before.Members[0], After: after, SourceBefore: source, SourceAfter: m.repos[after.RepositoryID], Backup: filepath.Join(parent, "original.git"), Staging: filepath.Join(parent, "checkout"), Admin: admin}
				if phase != "committed" {
					if err := m.save(before); err != nil {
						t.Fatal(err)
					}
				}
				if phase != "source-saved" && phase != "committed" {
					restore := txn.SourceAfter
					if inside {
						restore = txn.SourceBefore
					}
					if err := m.putRepairRepository(restore, !inside); err != nil {
						t.Fatal(err)
					}
				}
				link := filepath.Join(after.Path, ".git")
				if phase == "prepared" || phase == "original-moved" {
					if err := os.Remove(link); err != nil {
						t.Fatal(err)
					}
				}
				if phase == "prepared" {
					if err := os.Rename(txn.Backup, link); err != nil {
						t.Fatal(err)
					}
				}
				if err := writeCloneRepair(m.cloneRepairPath(before.ID, after.Name), txn); err != nil {
					t.Fatal(err)
				}
				if err := m.Close(); err != nil {
					t.Fatal(err)
				}
				reopened := newTest(t, m.root)
				got := reopened.items[before.ID].Members[0]
				if phase == "committed" {
					if !reflect.DeepEqual(got, after) || reopened.validate(ctx, got) != nil {
						t.Fatal("committed repair lost")
					}
				} else {
					if !reflect.DeepEqual(got, txn.Before) {
						t.Fatal("original record not restored")
					}
					if info, err := os.Stat(link); err != nil || !info.IsDir() {
						t.Fatal("original clone not restored")
					}
					if gitTest(t, got.Path, "branch", "--show-current") != "actual-work" {
						t.Fatal("original branch lost")
					}
					if _, ok := reopened.repos[after.RepositoryID]; ok && !inside {
						t.Fatal("partial alias retained")
					}
				}
				if paths, _ := filepath.Glob(filepath.Join(m.root, ".lazybox-collections/repairs/*.json")); len(paths) != 0 {
					t.Fatal("recovery journal retained")
				}
			})
		}
	}
}

func TestCloneRepairRetainsHistoryAfterWorkspaceDeletion(t *testing.T) {
	ctx := context.Background()
	m, c, _ := cloneRepairFixture(t, true)
	repaired, err := m.RepairMember(ctx, c.ID, c.Members[0].Name, false)
	if err != nil {
		t.Fatal(err)
	}
	got := repaired.Members[0]
	head := gitTest(t, got.Path, "rev-parse", "HEAD")
	if _, err := m.BeginDeletion(ctx, c.ID, c.Name, true, false, false, func(string) bool { return false }); err != nil {
		t.Fatal(err)
	}
	if _, err := m.FinishDeletion(ctx, c.ID, true, func(string) bool { return false }); err != nil {
		t.Fatal(err)
	}
	if gitTest(t, got.CommonDir, "rev-parse", "refs/heads/actual-work") != head {
		t.Fatal("history lost")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(got.CommonDir), "original.git")); err != nil {
		t.Fatal("recovery backup lost")
	}
	if !strings.Contains(gitTest(t, got.CommonDir, "log", "-1", "--format=%s", "actual-work"), "unpushed") {
		t.Fatal("unpushed commit lost")
	}
}

func TestCloneRepairRefusesFullRegistryWithoutChangingCheckout(t *testing.T) {
	m, c, _ := cloneRepairFixture(t, false)
	for i := len(m.repos); i < 512; i++ {
		id := fmt.Sprintf("unavailable-%d", i)
		m.repos[id] = Repository{ID: id, Path: filepath.Join(t.TempDir(), "missing")}
	}
	if _, err := m.RepairMember(context.Background(), c.ID, c.Members[0].Name, false); err == nil || !strings.Contains(err.Error(), "capacity") {
		t.Fatalf("registry overflow: %v", err)
	}
	if info, err := os.Stat(filepath.Join(c.Members[0].Path, ".git")); err != nil || !info.IsDir() {
		t.Fatal("clone changed")
	}
}

func TestUnpublishedRepairJournalDoesNotBlockStartup(t *testing.T) {
	m, c, _ := cloneRepairFixture(t, false)
	dir := filepath.Dir(m.cloneRepairPath(c.ID, c.Members[0].Name))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".repair-interrupted"), []byte("{\"Collection"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := newTest(t, m.root)
	if !reflect.DeepEqual(reopened.items[c.ID].Members, c.Members) {
		t.Fatal("unpublished journal changed workspace")
	}
}

func TestCloneRepairWithRelativeWorktreePreference(t *testing.T) {
	m, c, _ := cloneRepairFixture(t, false)
	member := c.Members[0]
	gitTest(t, member.Path, "config", "worktree.useRelativePaths", "true")
	repaired, err := m.RepairMember(context.Background(), c.ID, member.Name, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.validate(context.Background(), repaired.Members[0]); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(filepath.Dir(repaired.Members[0].CommonDir), "original.git")
	if gitTest(t, backup, "config", "--get", "worktree.useRelativePaths") != "true" {
		t.Fatal("original config modified")
	}
}

func TestCloneRepairRefusesRedirectedGitStoreWithoutChangingHome(t *testing.T) {
	m, c, home := cloneRepairFixture(t, false)
	member := c.Members[0]
	config := filepath.Join(home.Path, ".git", "config")
	before, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	gitTest(t, member.Path, "symbolic-ref", "HEAD", gitTest(t, home.Path, "symbolic-ref", "HEAD"))
	if err := os.WriteFile(filepath.Join(member.Path, ".git", "commondir"), []byte(filepath.Join(home.Path, ".git")), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RepairMember(context.Background(), c.ID, member.Name, false); err == nil {
		t.Fatal("redirected store accepted")
	}
	after, err := os.ReadFile(config)
	if err != nil || string(after) != string(before) {
		t.Fatal("home config changed")
	}
}
