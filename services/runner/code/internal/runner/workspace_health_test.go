package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/codecheckpoints"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
)

func healthRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "initial"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	return repo
}

// A workspace whose source clone was deleted while no Runner ran (as for
// module-record-store) is found broken when the next Runner starts, with no
// request asking: the workspace list, the agents' briefing and the turn
// checkpoints all read that result.
func TestRunnerStartFindsAWorkspaceWhoseSourceIsGone(t *testing.T) {
	repo := healthRepo(t)
	config := Config{State: t.TempDir(), OutputFallbackRoot: t.TempDir(), WorktreeRoot: t.TempDir(), Repositories: []collections.Repository{{ID: "api", Path: repo}}}
	first, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	c, err := first.Collections.Create(context.Background(), "health", collections.Spec{Name: "Store", Members: []collections.MemberSpec{{Name: "api", RepositoryID: "api"}}})
	if err != nil {
		t.Fatal(err)
	}
	first.healthChecks.Wait()
	_ = first.Close()
	if err := os.RemoveAll(filepath.Join(repo, ".git")); err != nil {
		t.Fatal(err)
	}

	b, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	b.healthChecks.Wait()
	if got := b.Collections.Health(c.ID); len(got) != 1 || got[0].State != collections.SourceMissing || got[0].Member != "api" {
		t.Fatalf("the Runner's start did not find the source gone: %+v", got)
	}
	briefing := b.workspaceHealthBriefing(c.ID)
	if !strings.Contains(briefing, "- api: the clone it belongs to") || !strings.Contains(briefing, "Do not edit, build or commit in them") {
		t.Fatalf("the agents are not told: %q", briefing)
	}
	found := false
	for _, section := range b.briefingSections("claude", "", c.ID, false) {
		found = found || (section.id == "workspace-health" && section.text == briefing)
	}
	if !found {
		t.Fatal("the briefing has no section for the broken repository")
	}
}

// A turn that could not checkpoint a repository checks the workspace again,
// so a repository that broke while the Runner ran is shown and explained;
// once it works again, the agents are told they may use it.
func TestAMissedCheckpointChecksTheWorkspaceAgain(t *testing.T) {
	repo := healthRepo(t)
	b, err := New(Config{State: t.TempDir(), OutputFallbackRoot: t.TempDir(), WorktreeRoot: t.TempDir(), Repositories: []collections.Repository{{ID: "api", Path: repo}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	c, err := b.Collections.Create(context.Background(), "health", collections.Spec{Name: "Store", Members: []collections.MemberSpec{{Name: "api", RepositoryID: "api"}}})
	if err != nil {
		t.Fatal(err)
	}
	b.healthChecks.Wait()
	gitDir := filepath.Join(repo, ".git")
	if err := os.Rename(gitDir, gitDir+".away"); err != nil {
		t.Fatal(err)
	}
	// Every repository checkpointed: nothing is checked.
	b.checkpointMissed(c.ID, codecheckpoints.Point{Repos: []codecheckpoints.RepoPoint{{Member: "api"}}})
	b.healthChecks.Wait()
	if h := b.Collections.Health(c.ID); len(h) != 0 {
		t.Fatalf("checked although nothing failed: %+v", h)
	}
	b.checkpointMissed(c.ID, codecheckpoints.Point{Repos: []codecheckpoints.RepoPoint{{Member: "api", Error: "fatal: not a git repository"}}})
	b.healthChecks.Wait()
	if h := b.Collections.Health(c.ID); len(h) != 1 || h[0].State != collections.SourceMissing {
		t.Fatalf("a missed checkpoint did not check the workspace: %+v", h)
	}
	if b.workspaceHealthBriefing(c.ID) == "" {
		t.Fatal("the agents are not told")
	}
	if err := os.Rename(gitDir+".away", gitDir); err != nil {
		t.Fatal(err)
	}
	b.CheckWorkspaceHealth(c.ID)
	b.healthChecks.Wait()
	if text := b.workspaceHealthBriefing(c.ID); text != "" {
		t.Fatalf("a repository that works again is still reported: %q", text)
	}
}
