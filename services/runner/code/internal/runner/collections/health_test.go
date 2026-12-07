package collections

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each way a workspace repository can stop being usable is told apart, in
// plain words, by a check that requests only read: the source clone gone (as
// for module-record-store), the checkout taken by another repository or a
// separate clone, its Git link or its folder gone.
func TestHealthClassifiesEveryBrokenMember(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		break_ func(t *testing.T, repo Repository, member Member)
		state  string
		says   string
	}{
		{"healthy", func(*testing.T, Repository, Member) {}, Healthy, ""},
		{"source clone gone", func(t *testing.T, repo Repository, member Member) {
			if err := os.RemoveAll(member.CommonDir); err != nil {
				t.Fatal(err)
			}
		}, SourceMissing, "is gone, so Git cannot open it"},
		{"another repository's checkout", func(t *testing.T, repo Repository, member Member) {
			other := repoTest(t)
			gitTest(t, repo.Path, "worktree", "remove", member.Path)
			gitTest(t, other.Path, "worktree", "add", "-b", "other-work", member.Path)
		}, ForeignWorktree, "belongs to another repository"},
		{"a separate clone in its place", func(t *testing.T, repo Repository, member Member) {
			gitTest(t, repo.Path, "worktree", "remove", member.Path)
			gitTest(t, repo.Path, "clone", "--quiet", repo.Path, member.Path)
		}, SeparateClone, "separate clone"},
		{"git link gone", func(t *testing.T, repo Repository, member Member) {
			if err := os.Remove(filepath.Join(member.Path, ".git")); err != nil {
				t.Fatal(err)
			}
		}, LinkMissing, "link to Git is missing"},
		{"folder gone", func(t *testing.T, repo Repository, member Member) {
			if err := os.RemoveAll(member.Path); err != nil {
				t.Fatal(err)
			}
		}, FolderMissing, "folder is gone"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := repoTest(t)
			m := newTest(t, t.TempDir(), repo)
			c, err := m.Create(ctx, "health-"+strings.ReplaceAll(tc.name, " ", "-"), specTest(repo.ID))
			if err != nil {
				t.Fatal(err)
			}
			member := c.Members[0]
			tc.break_(t, repo, member)
			if m.Health(c.ID) != nil {
				t.Fatal("a workspace never checked has a result")
			}
			got, err := m.CheckHealth(ctx, c.ID)
			if err != nil || len(got) != 1 {
				t.Fatalf("check: %+v, %v", got, err)
			}
			h := got[0]
			if h.Member != member.Name || h.State != tc.state || !strings.Contains(h.Detail, tc.says) {
				t.Fatalf("%s: got %+v, want %s saying %q", tc.name, h, tc.state, tc.says)
			}
			// Requests read the kept result; nothing runs Git again for them.
			if cached := m.Health(c.ID); len(cached) != 1 || cached[0] != h {
				t.Fatalf("the result was not kept: %+v", cached)
			}
			m.ForgetHealth(c.ID)
			if m.Health(c.ID) != nil {
				t.Fatal("a forgotten check is still served")
			}
		})
	}
}

// Repair is offered only where it works: a source gone whose repository is
// registered again (repair.go).
func TestHealthSaysWhenRepairCanBringItBack(t *testing.T) {
	ctx := context.Background()
	repo := repoTest(t)
	m := newTest(t, t.TempDir(), repo)
	c, err := m.Create(ctx, "repairable", specTest(repo.ID))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(c.Members[0].CommonDir); err != nil {
		t.Fatal(err)
	}
	got, _ := m.CheckHealth(ctx, c.ID)
	if len(got) != 1 || got[0].State != SourceMissing || got[0].Repairable {
		t.Fatalf("with nothing registered again, Repair cannot help: %+v", got)
	}
}
