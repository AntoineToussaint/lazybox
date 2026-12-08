package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func TestWorkspaceRepairCLIUsesOwnerBoundaryAndExplicitSessionStop(t *testing.T) {
	r := newTestRunner(t)
	ctx := context.Background()
	source := t.TempDir()
	git := func(path string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", path}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	git(source, "init", "-b", "main")
	git(source, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "initial")
	remote := "https://github.com/acme/repair-cli"
	git(source, "remote", "add", "origin", remote)
	git(source, "update-ref", "refs/remotes/origin/main", "HEAD")
	git(source, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	registered, err := r.bench.Collections.RegisterRepository(ctx, collections.Repository{ID: "repair-cli", Name: "repair-cli", Path: source, SourceURL: remote})
	if err != nil {
		t.Fatal(err)
	}
	created, err := r.service.CreateCollection(ctx, &pb.CreateCollectionRequest{RequestKey: "repair-cli", Spec: &pb.CollectionSpec{Name: "Repair workspace", Members: []*pb.WorktreeSpec{{Name: "api", RepositoryId: registered.ID}}}})
	if err != nil {
		t.Fatal(err)
	}
	r.collection = created.Collection
	session, native := r.open("Keep this conversation")
	agent := r.agentEnv(session, native.Open.Env)
	member := r.collection.Members[0]
	git(source, "worktree", "remove", "--force", member.Path)
	git(source, "clone", "--quiet", source, member.Path)
	git(member.Path, "remote", "set-url", "origin", remote)
	git(member.Path, "checkout", "-b", "actual-work")
	git(member.Path, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "unpublished")
	head := git(member.Path, "rev-parse", "HEAD")
	if out := r.cli(agent, "", "workspace", "repair", r.collection.Id, "api", "--stop-sessions"); out.code != exitDenied {
		t.Fatalf("agent escaped boundary: %+v", out)
	}
	if out := r.cli(r.owner(), "", "workspace", "repair", r.collection.Id, "api"); out.code != exitUsage || !strings.Contains(out.err.Error(), "--stop-sessions") {
		t.Fatalf("implicit session stop: %+v", out)
	}
	if out := r.cli(r.owner(), "", "workspace", "repair", r.collection.Id, "api", "missing", "--stop-sessions"); out.code != exitUsage {
		t.Fatalf("missing member: %+v", out)
	}
	if !r.bench.Active(session.Id) {
		t.Fatal("invalid request stopped the session")
	}
	if out := r.cli(r.owner(), "", "workspace", "repair", r.collection.Id, "api", "--stop-sessions"); out.code != 0 {
		t.Fatalf("repair: %+v %v", out, out.err)
	}
	if r.bench.Active(session.Id) {
		t.Fatal("writer still active")
	}
	if _, err := r.bench.Get(session.Id); err != nil {
		t.Fatal("conversation lost", err)
	}
	if info, err := os.Stat(filepath.Join(member.Path, ".git")); err != nil || info.IsDir() {
		t.Fatal("not a worktree")
	}
	if git(member.Path, "rev-parse", "HEAD") != head {
		t.Fatal("commit lost")
	}
	if _, err := r.bench.Collections.Acquire(ctx, r.collection.Id, "new-session", r.bench.Active); err != nil {
		t.Fatal("workspace blocked", err)
	}
}
