package collections

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
		// Its source gone too, a clone in its place is still a clone Git opens.
		{"a separate clone in its place and its source gone", func(t *testing.T, repo Repository, member Member) {
			gitTest(t, repo.Path, "worktree", "remove", member.Path)
			gitTest(t, repo.Path, "clone", "--quiet", repo.Path, member.Path)
			if err := os.RemoveAll(member.CommonDir); err != nil {
				t.Fatal(err)
			}
		}, SeparateClone, "separate clone"},
		// Git 2.48 can record a checkout by a path relative to its
		// administrative folder (worktree.useRelativePaths): it is the same checkout.
		{"registered by a relative path", func(t *testing.T, repo Repository, member Member) {
			admin := strings.TrimSpace(gitTest(t, member.Path, "rev-parse", "--absolute-git-dir"))
			relative, err := filepath.Rel(admin, filepath.Join(member.Path, ".git"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(admin, "gitdir"), []byte(relative+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, Healthy, ""},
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
			canceled, cancel := context.WithCancel(ctx)
			cancel()
			if _, err := m.CheckHealth(canceled, c.ID); err != context.Canceled {
				t.Fatalf("canceled check: %v", err)
			}
			if cached := m.Health(c.ID); len(cached) != 1 || cached[0] != h {
				t.Fatalf("cancellation erased the last check: %+v", cached)
			}
			m.ForgetHealth(c.ID)
			if m.Health(c.ID) != nil {
				t.Fatal("a forgotten check is still served")
			}
		})
	}
}

// cutContext is done from the start but says so only after `after` questions:
// a deadline that passes while Git runs for a member.
type cutContext struct {
	context.Context
	asked atomic.Int32
	after int32
	done  chan struct{}
}

func (c *cutContext) Done() <-chan struct{} { return c.done }
func (c *cutContext) Err() error {
	if c.asked.Add(1) > c.after {
		return context.DeadlineExceeded
	}
	return nil
}

// A check cut short while Git ran for a member records nothing: Git was
// stopped, which says nothing of the checkout. It was kept as "broken: Git
// refuses it: context canceled" when the member was the workspace's last.
func TestHealthCheckCutShortRecordsNothing(t *testing.T) {
	repo := repoTest(t)
	m := newTest(t, t.TempDir(), repo)
	c, err := m.Create(context.Background(), "health-cut-short", specTest(repo.ID))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	close(done)
	got, err := m.CheckHealth(&cutContext{Context: context.Background(), after: 1, done: done}, c.ID)
	if err == nil || got != nil || m.Health(c.ID) != nil {
		t.Fatalf("a check cut short was kept: %+v, %v, cached %+v", got, err, m.Health(c.ID))
	}
	// At Runner start every workspace has its own limit: one that has none
	// left is not recorded, and the check goes on to the next.
	m.CheckAllHealth(context.Background(), time.Nanosecond)
	if kept := m.Health(c.ID); kept != nil {
		t.Fatalf("a check with no time left was kept: %+v", kept)
	}
	m.CheckAllHealth(context.Background(), time.Minute)
	if kept := m.Health(c.ID); len(kept) != 1 || kept[0].State != Healthy {
		t.Fatalf("checked with time to spare: %+v", kept)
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
