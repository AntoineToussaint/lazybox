package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
)

// The artifact watcher stats a tracked file through the workspace's
// confinement and reads it only when that changed: a file nobody can read
// (chmod 0) whose stamp is unchanged is never read again, and an edit is
// picked up. The stamp is confined like a read.
func TestArtifactWatcherReadsATrackedFileOnlyWhenItChanged(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a chmod-0 file")
	}
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "initial"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	// The background watcher polls once at start; the test polls by hand.
	b, err := New(Config{State: t.TempDir(), OutputFallbackRoot: t.TempDir(), WorktreeRoot: t.TempDir(), Repositories: []collections.Repository{{ID: "api", Path: repo}}, ArtifactPoll: time.Hour, ArtifactDebounce: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	ctx := context.Background()
	c, err := b.Collections.Create(ctx, "stamps", collections.Spec{Name: "Plans", Members: []collections.MemberSpec{{Name: "api", RepositoryID: "api"}}})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(c.Members[0].Path, "PLAN.md")
	if err = os.WriteFile(file, []byte("# Plan\nv1"), 0o644); err != nil {
		t.Fatal(err)
	}
	member, _ := filepath.Rel(c.Root, c.Members[0].Path)
	doc, err := b.Artifacts.Track(c.ID, member+"/PLAN.md", "", "plan", "# Plan\nv1", artifacts.Author{Kind: "person"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(file, 0o644) })
	poll := func() artifacts.Document {
		t.Helper()
		b.Artifacts.PollChanged(ctx, b.readArtifactFile, b.stampArtifactFile, 0)
		d, err := b.Artifacts.Get(c.ID, doc.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	poll()
	// Unreadable but unchanged: a read would report "cannot be read".
	if err = os.Chmod(file, 0); err != nil {
		t.Fatal(err)
	}
	if d := poll(); d.TrackingProblem != "" {
		t.Fatalf("an unchanged file was read again: %q", d.TrackingProblem)
	}
	if err = os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	// An edit changes the stamp: it is read, and becomes a version once settled.
	if err = os.WriteFile(file, []byte("# Plan\nv2 by an agent"), 0o644); err != nil {
		t.Fatal(err)
	}
	poll()
	if d := poll(); d.ContentVersion != 2 || d.Content != "# Plan\nv2 by an agent" {
		t.Fatalf("the edit was not picked up: version %d %q", d.ContentVersion, d.Content)
	}

	// Confined like a read: nothing outside the workspace is stamped.
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err = os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(outside, filepath.Join(c.Members[0].Path, "escape.md")); err != nil {
		t.Fatal(err)
	}
	for _, reference := range []string{"../../escape", outside, member + "/escape.md"} {
		if _, err := b.Collections.StatFile(ctx, c.ID, reference); err == nil {
			t.Fatalf("stamped %q, outside the workspace", reference)
		}
	}
}
