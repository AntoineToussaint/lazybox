package transport

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	items "github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github/githubtest"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

type pilotGitHub struct {
	*github.Client
	comments []string
}

func (g *pilotGitHub) PilotComments(context.Context, string, string, int64) ([]string, error) {
	return g.comments, nil
}

func TestAutoPilotBackgroundDispatch(t *testing.T) {
	for _, stop := range []string{"pause", "budget", "repeat-failure", "closed"} {
		t.Run(stop, func(t *testing.T) {
			f := newItemsFixture(t)
			ctx := context.Background()
			b := f.bench
			branch := "pilot/test"
			f.checkoutPushed(t, branch)
			provider := &pilotGitHub{Client: github.NewAt(f.github.URL)}
			b.GitHubItems = provider
			f.github.Update(func(s *githubtest.Server) {
				s.Pulls["team/api"] = []*githubtest.PR{{Number: 7, Head: branch, Base: "main", HeadSHA: "initial", State: "open", CreatedAt: time.Now()}}
			})
			b.TrackItems(ctx)
			req := &pb.SetPullRequestPilotRequest{CollectionId: f.mine.Id, Member: "api", Repository: "team/api", Number: 7, SessionId: f.session.ID, Ci: true, Comments: true}
			if _, err := f.client.SetPullRequestPilot(bearer(timeout(t), f.agentToken), req); err == nil {
				t.Fatal("agent changed its own grant")
			}
			owner := bearer(timeout(t), ownerToken)
			p, err := f.client.SetPullRequestPilot(owner, req)
			if err != nil || !p.GetActive() {
				t.Fatalf("enable: %v %v", p, err)
			}
			b.TrackItems(ctx)
			state := func() items.Pilot {
				t.Helper()
				p, ok := b.WorkItems().Pilot(f.mine.Id, items.GitHubRef("team/api", 7))
				if !ok {
					t.Fatal("missing grant")
				}
				return p
			}
			if state().Remaining != 5 {
				t.Fatal("no event should start a turn")
			}
			f.github.Update(func(s *githubtest.Server) {
				s.Checks["initial"] = []githubtest.Check{{ID: 1, Name: "unit", Status: "completed", Conclusion: "failure"}}
			})
			b.TrackItems(ctx)
			if op := f.applied(t); !strings.Contains(op.Text, "Diagnose the failing checks") {
				t.Fatal(op.Text)
			}
			b.TrackItems(ctx)
			if state().Remaining != 4 {
				t.Fatal("same failing head dispatched twice")
			}
			provider.comments = []string{"comment-A"}
			b.TrackItems(ctx)
			if op := f.applied(t); !strings.Contains(op.Text, "comment-A") || strings.Contains(op.Text, "Diagnose the failing checks") {
				t.Fatal(op.Text)
			}
			if stop == "pause" {
				req.Pause = true
				if _, err := f.client.SetPullRequestPilot(owner, req); err != nil {
					t.Fatal(err)
				}
			} else if stop == "closed" || stop == "repeat-failure" {
				f.github.Update(func(s *githubtest.Server) {
					pr := s.Pulls["team/api"][0]
					if stop == "closed" {
						pr.State = "closed"
						return
					}
					pr.HeadSHA = "later"
					s.Checks["later"] = s.Checks["initial"]
				})
				b.TrackItems(ctx)
			} else {
				for i := range 3 {
					provider.comments = append(provider.comments, fmt.Sprintf("comment-%d", i))
					b.TrackItems(ctx)
					f.applied(t)
				}
			}
			before := state()
			if before.Active {
				t.Fatal("expected stopped grant", before)
			}
			provider.comments = append(provider.comments, "another")
			b.TrackItems(ctx)
			if after := state(); after.Remaining != before.Remaining || after.Active {
				t.Fatal(after)
			}
			select {
			case op := <-f.agent.Applied:
				t.Fatalf("unexpected turn %v", op)
			default:
			}
			disk, err := items.Open(filepath.Join(b.Config.State, "items", "items.json"))
			if err != nil {
				t.Fatal(err)
			}
			saved, _ := disk.Pilot(f.mine.Id, items.GitHubRef("team/api", 7))
			if saved.Active || saved.Remaining != before.Remaining || len(saved.Seen) != len(before.Seen) {
				t.Fatal("grant did not survive reopen", saved)
			}
		})
	}
}

func TestPullTriggerOnlyWakesForRequestedWork(t *testing.T) {
	for _, action := range []string{"review", "fix", "checks", "merged", "superseded"} {
		t.Run(action, func(t *testing.T) {
			f := newItemsFixture(t)
			ctx := t.Context()
			f.checkoutPushed(t, "test/watch")
			sha := runGit(t, f.worktree, "rev-parse", "HEAD")
			provider := &pilotGitHub{Client: github.NewAt(f.github.URL)}
			f.bench.GitHubItems = provider
			f.github.Update(func(s *githubtest.Server) {
				s.Pulls["team/api"] = []*githubtest.PR{{Number: 7, Head: "test/watch", Base: "main", HeadSHA: sha, State: "open", CreatedAt: time.Now()}}
				s.Checks[sha] = []githubtest.Check{{ID: 2, Name: "build", Status: "in_progress"}}
			})
			f.bench.TrackItems(ctx)
			l := f.links(t)["team/api#7"]
			req := &pb.SetPullTriggerRequest{CollectionId: f.mine.Id, SessionId: f.session.ID, Ref: l.Item.Ref, ExpectedHead: sha, ExpectedBase: "main", Action: action}
			if action == "superseded" {
				req.Action = "merge"
				req.Method = "merge"
			}
			if _, err := f.client.SetPullTrigger(bearer(timeout(t), ownerToken), req); err != nil {
				t.Fatal(err)
			}
			f.bench.TrackItems(ctx)
			if !f.links(t)["team/api#7"].Triggers[0].Active {
				t.Fatal("premature dispatch")
			}
			provider.comments = []string{"review-comment-1"}
			f.github.Update(func(s *githubtest.Server) {
				pr := s.Pulls["team/api"][0]
				switch action {
				case "merged":
					pr.State = "closed"
					pr.Merged = true
				case "superseded":
					pr.HeadSHA = strings.Repeat("b", 40)
					pr.MergeableState = "clean"
					s.Checks[pr.HeadSHA] = []githubtest.Check{{Name: "build", Status: "completed", Conclusion: "success"}}
				default:
					s.Checks[sha] = []githubtest.Check{{ID: 2, Name: "build", Status: "completed", Conclusion: "failure"}}
				}
			})
			f.bench.TrackItems(ctx)
			row := f.links(t)["team/api#7"].Triggers[0]
			if row.Active {
				t.Fatalf("still waiting: %v", row)
			}
			if action == "review" || action == "fix" {
				if !strings.Contains(row.Status, "requested") {
					t.Fatal(row)
				}
				op := f.applied(t)
				if !strings.Contains(op.Text, sha) || strings.Contains(op.Text, "review-comment-1") != (action == "review") {
					t.Fatal(op.Text)
				}
			} else if row.Status != map[string]string{"checks": "Checks failed", "merged": "Merged", "superseded": "Stopped · PR revision or target changed"}[action] {
				t.Fatal(row)
			}
			f.bench.TrackItems(ctx)
			select {
			case op := <-f.agent.Applied:
				t.Fatalf("unexpected agent turn %v", op)
			default:
			}
		})
	}
}
