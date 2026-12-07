package transport

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitpublish"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/githubconnection"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github/githubtest"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func denied(t *testing.T, what string, err error) {
	t.Helper()
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("%s: got %v, want PermissionDenied", what, err)
	}
}

// missionGitHubFixture publishes real commits to a local bare remote and serves GitHub observations for its heads.
func missionGitHubFixture(t *testing.T, f *terminalFixture) (*githubtest.Server, *int) {
	t.Helper()
	source := f.bench.Collections.Repositories()[0].Path
	remote := filepath.Join(t.TempDir(), "remote.git")
	runGit(t, source, "init", "--bare", "-b", "main", remote)
	runGit(t, source, "config", "user.name", "Fixture")
	runGit(t, source, "config", "user.email", "test@example.invalid")
	runGit(t, source, "config", "url."+remote+".insteadOf", "https://github.com/fixture-team/api.git")
	runGit(t, source, "remote", "add", "origin", "https://github.com/fixture-team/api.git")
	runGit(t, source, "push", "origin", "main")
	fake := githubtest.New(t, "ghp_personal_fixture")
	fake.Repos["fixture-team/api"] = "main"
	fake.AddIssue("fixture-team/api", githubtest.Issue{Number: 812, Title: "Parser fixes", Body: "Handle refunds"})
	f.bench.GitHub.Close()
	auth, err := githubconnection.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.bench.GitHub, err = githubconnection.New(auth, &fixtureGitHub{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.ConnectGitHubPersonalToken(timeout(t), &pb.ConnectGitHubPersonalTokenRequest{Token: fake.Token}); err != nil {
		t.Fatal(err)
	}
	f.bench.GitHubPulls = github.NewAt(fake.URL)
	f.bench.GitHubIssues = github.NewAt(fake.URL)
	pushes := 0
	f.bench.PushReviewedBranch = func(ctx context.Context, path, token, branch, head, destination string) (gitpublish.Pushed, error) {
		pushed, err := (gitpublish.Git{}).PushReviewed(ctx, path, token, branch, head, destination)
		if err != nil {
			return pushed, err
		}
		pushes++
		fake.SetHead("fixture-team/api", destination, head)
		result := "failure"
		if pushes > 1 {
			result = "success"
		}
		fake.Update(func(s *githubtest.Server) {
			s.Checks[head] = []githubtest.Check{{Name: "build", Status: "completed", Conclusion: result, URL: "https://example.invalid/jobs/build"}}
		})
		return pushed, nil
	}
	return fake, &pushes
}

func contains(list []string, value string) bool {
	for _, v := range list {
		if v == value {
			return true
		}
	}
	return false
}
