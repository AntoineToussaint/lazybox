package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/installation"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/version"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// Doctor says which lazybox agents reach: fine, fine though another one comes
// first in the person's startup files, or broken with the fix.
func TestDoctorReportsWhichLazyboxAgentsReach(t *testing.T) {
	cli := "/Applications/Lazybox.app/Contents/Resources/runtime/bin/lazybox"
	for _, c := range []struct {
		name   string
		in     *pb.AgentCliCheck
		status string
		detail []string
		fix    string
	}{
		{"unchecked", nil, checkWarn, []string{"not checked"}, ""},
		{"clean", &pb.AgentCliCheck{Cli: cli, Fixed: true}, checkOK, []string{cli}, ""},
		{"shadowed and fixed", &pb.AgentCliCheck{Cli: cli, Shadow: "/Users/me/.cargo/bin/lazybox", ShadowIn: []string{"zsh -c", "zsh -lc"}, Fixed: true}, checkOK, []string{cli, "/Users/me/.cargo/bin/lazybox", "zsh -lc", "puts its own back first"}, ""},
		{"unfixed", &pb.AgentCliCheck{Cli: cli, Shell: "/bin/sh", Shadow: "/usr/local/bin/lazybox", Unfixed: []string{"sh -lc finds /usr/local/bin/lazybox"}}, checkFail, []string{"sh -lc finds /usr/local/bin/lazybox"}, "Remove or rename /usr/local/bin/lazybox"},
		{"probe failed", &pb.AgentCliCheck{Cli: cli, Shell: "/bin/zsh", Problem: "timed out"}, checkWarn, []string{"/bin/zsh", "timed out"}, ""},
	} {
		got := agentCLICheck(c.in)
		if got.ID != "agent-cli" || got.Status != c.status {
			t.Errorf("%s: %+v, want %s", c.name, got, c.status)
		}
		for _, want := range c.detail {
			if !strings.Contains(got.Detail, want) {
				t.Errorf("%s: detail %q lacks %q", c.name, got.Detail, want)
			}
		}
		if !strings.HasPrefix(got.Fix, c.fix) || (c.fix != "" && !strings.Contains(got.Fix, cli)) {
			t.Errorf("%s: fix %q", c.name, got.Fix)
		}
	}
}

// `lazybox --version` names Lazybox V2, so an agent can tell this CLI from
// V1's (which prints `lazybox 0.1.x`).
func TestVersionNamesLazyboxV2(t *testing.T) {
	if os.Getenv("LAZYBOX_TEST_VERSION_MAIN") == "1" {
		os.Args = []string{"lazybox", "--version"}
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestVersionNamesLazyboxV2$")
	cmd.Env = append(os.Environ(), "LAZYBOX_TEST_VERSION_MAIN=1")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: %s\n%s", err, out, stderr.String())
	}
	// The child is this test binary again: its TestMain must not compile the
	// remote fixture inside this test's deadline.
	if strings.Contains(stderr.String(), buildingRemoteFixture) {
		t.Fatalf("the --version child built the remote fixture:\n%s", stderr.String())
	}
	if line := strings.SplitN(string(out), "\n", 2)[0]; line != "lazybox "+version.String()+" (Lazybox V2)" {
		t.Fatalf("--version printed %q", line)
	}
}

func TestDoctorDanglingGitdir(t *testing.T) {
	member := t.TempDir()
	if err := os.WriteFile(member+"/.git", []byte("gitdir: metadata\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkGitdir(member); !os.IsNotExist(err) {
		t.Fatalf("dangling gitdir: %v", err)
	}
	if err := os.Mkdir(member+"/metadata", 0700); err != nil {
		t.Fatal(err)
	}
	if err := checkGitdir(member); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorWorktreeChecks(t *testing.T) {
	member := t.TempDir()
	if err := os.WriteFile(member+"/.git", []byte("gitdir: missing\n"), 0600); err != nil {
		t.Fatal(err)
	}
	checks := worktreeChecks([]*pb.Collection{{Id: "ws", Name: "Workspace", Members: []*pb.CollectionWorktree{
		{Ready: true, Path: member, Spec: &pb.WorktreeSpec{Name: "store"}},
		{Path: member, Spec: &pb.WorktreeSpec{Name: "pending"}},
	}}})
	if len(checks) != 1 || checks[0].ID != "worktree-ws-store" || checks[0].Title != "Workspace/store" || checks[0].Status != checkFail || !strings.Contains(checks[0].Detail, "missing") {
		t.Fatalf("worktree checks = %+v", checks)
	}
}

// A storage.json Lazybox cannot use is what doctor names, with the file to
// fix: not a missing release.
func TestDoctorNamesAStorageFileItCannotUse(t *testing.T) {
	path := "/Users/me/.config/lazybox/storage.json"
	c := &cli{ctx: context.Background(), getenv: func(string) string { return "" }, now: time.Now,
		install: setup{installer: func() (installation.Installer, error) {
			return installation.Installer{}, &installation.StorageError{Path: path, Err: errors.New("version must be 1")}
		}}}
	checks := c.diagnose(context.Background())
	if len(checks) != 1 || checks[0].ID != "storage" || checks[0].Status != checkFail || !strings.Contains(checks[0].Detail, "version must be 1") || !strings.Contains(checks[0].Fix, path) {
		t.Fatalf("checks: %+v", checks)
	}
}
