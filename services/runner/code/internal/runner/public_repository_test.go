package runner

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/repositories"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
)

type publicClone struct {
	t      *testing.T
	source string
}

func (c publicClone) Clone(ctx context.Context, url, dst, token string) error {
	if token != "" || url != "https://github.com/Outside/Project.git" {
		c.t.Error("unexpected URL or credential for public clone")
	}
	return exec.CommandContext(ctx, "git", "clone", "--bare", c.source, dst).Run()
}

func TestPublicRepositoryRequest(t *testing.T) {
	for _, mode := range []string{"ask", "legacy", "retry", "full", "replaced", "private", "disabled", "redirect", "unqualified", "foreign", "offline"} {
		t.Run(mode, func(t *testing.T) {
			f := newRequestFixture(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if mode == "foreign" || mode == "unqualified" || mode == "offline" || r.Header.Get("Authorization") != "" || r.URL.Path != "/repos/outside/project" {
					t.Errorf("unexpected public lookup %s", r.URL.Path)
				}
				repo := github.Repository{ID: 121, Name: "Project", FullName: "Outside/Project", HTMLURL: "https://github.com/Outside/Project", CloneURL: "https://github.com/Outside/Project.git", Private: mode == "private", Disabled: mode == "disabled"}
				if mode == "redirect" {
					repo.FullName = "Another/Project"
					repo.HTMLURL = "https://github.com/Another/Project"
					repo.CloneURL = repo.HTMLURL + ".git"
				}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(repo)
			}))
			defer server.Close()
			f.b.GitHubAPI = github.NewAt(server.URL)
			importer, err := repositories.New(t.TempDir(), f.b.Collections, publicClone{t, gitRepository(t)})
			if err != nil {
				t.Fatal(err)
			}
			f.b.RepositoryImporter = importer
			query := "outside/project"
			switch mode {
			case "full":
				f.agent.activity.Lock()
				f.agent.Options.Permission = "yolo"
				f.agent.activity.Unlock()
				query = "https://github.com/Outside/Project.git"
			case "foreign":
				query = "https://elsewhere.invalid/outside/project"
			case "unqualified":
				query = "unlisted"
			case "offline", "legacy", "retry":
				enabled := false
				f.b.Config.RepositoryCatalog.GitHubEnabled = &enabled
			}
			r := f.ask(t, query, "inspect upstream")
			switch mode {
			case "legacy", "retry":
				if _, ok := r.Match(); ok {
					t.Fatal("expected an older card with no candidate")
				}
				f.b.Config.RepositoryCatalog.GitHubEnabled = nil
				if _, err = f.b.AddRequestedRepositories(t.Context(), "wrong", f.workspace.ID, r.ID, []string{"github:other/project"}, nil, func(string, string) error { return nil }); err == nil {
					t.Fatal("accepted an unrelated name")
				}
				if mode == "retry" {
					f.agent.activity.Lock()
					f.agent.Options.Permission = "yolo"
					f.agent.activity.Unlock()
					if retried := f.ask(t, query, "retry"); retried.State != RequestAdded {
						t.Fatalf("retry: %+v", retried)
					}
				} else {
					f.add(t, r.ID, "github:outside/project")
				}
				r, err = f.b.GetRepositoryRequest(r.ID)
				if err != nil {
					t.Fatal(err)
				}
			case "ask", "replaced":
				top, ok := r.Match()
				if !ok || top.Identity != "github:outside/project" || r.State != RequestPending {
					t.Fatalf("expected a public candidate: %+v", r)
				}
				if mode == "replaced" {
					replacement := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						json.NewEncoder(w).Encode(github.Repository{ID: 122, Name: "Project", FullName: "Outside/Project", HTMLURL: "https://github.com/Outside/Project", CloneURL: "https://github.com/Outside/Project.git"})
					}))
					defer replacement.Close()
					f.b.GitHubAPI = github.NewAt(replacement.URL)
					if _, err = f.b.AddRequestedRepositories(t.Context(), "changed", f.workspace.ID, r.ID, []string{top.Identity}, nil, func(string, string) error { return nil }); err == nil {
						t.Fatal("accepted a replacement")
					}
					return
				}
				f.add(t, r.ID, top.Identity)
				r, err = f.b.GetRepositoryRequest(r.ID)
				if err != nil {
					t.Fatal(err)
				}
			case "full":
				if r.ID != "" {
					t.Fatal("unnecessary approval")
				}
			default:
				if r.State != RequestPending || len(r.Candidates) != 0 {
					t.Fatalf("unexpected public match: %+v", r)
				}
				return
			}
			if r.State != RequestAdded || len(r.Added) != 1 || !r.Added[0].Ready || r.Added[0].Identity != "github:outside/project" {
				t.Fatalf("no verified worktree: %+v", r)
			}
		})
	}
}
