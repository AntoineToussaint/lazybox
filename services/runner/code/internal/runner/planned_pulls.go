package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitpublish"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	workitems "github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
)

// PlanMissionPulls freezes the destination of each changed member before the first push.
func (b *Bench) PlanMissionPulls(ctx context.Context, s missionv2.State, c missionv2.Candidate) ([]missionv2.Pull, error) {
	if b.GitHub == nil || b.GitHubPulls == nil {
		return nil, errors.New("connect GitHub to publish pull requests")
	}
	ws, err := b.Collections.Get(c.Workspace)
	if err != nil {
		return nil, err
	}
	base := plannedHeads(s.Baseline)
	heads := plannedHeads(c.Members)
	var pulls []missionv2.Pull
	issueRepo := ""
	var number int64
	if s.Origin != nil && s.Origin.Provider == "github" && s.Origin.Kind == "issue" {
		issueRepo, number, _ = workitems.ParseGitHubKey(s.Origin.Key)
	}
	for _, m := range ws.Members {
		head := heads[m.Name]
		if head == "" {
			return nil, errors.New("candidate membership changed")
		}
		if head == base[m.Name] {
			continue
		}
		repo := b.githubOrigin(ctx, m.Path)
		if repo == "" {
			return nil, fmt.Errorf("member %s has no GitHub origin", m.Name)
		}
		p := missionv2.Pull{Member: m.Name, Head: head, Repository: repo, Branch: "lazybox/mission-" + c.ID + "/" + m.Name}
		if strings.EqualFold(repo, issueRepo) {
			p.IssueReference = fmt.Sprintf("Fixes #%d", number)
			issueRepo = ""
		}
		pulls = append(pulls, p)
	}
	if len(pulls) == 0 {
		return nil, errors.New("the candidate has no changed members to publish")
	}
	plan, err := s.ActivePlan()
	if err != nil {
		return nil, err
	}
	for _, gate := range plan.RequireMerged {
		if heads[gate.Member] == base[gate.Member] {
			return nil, fmt.Errorf("no changes to publish for required member %s", gate.Member)
		}
	}
	return pulls, nil
}

// publishTimeout bounds one member's push and pull-request round trip.
const publishTimeout = 5 * time.Minute

// publishMissionPulls pushes each frozen destination and records its pull
// request. The network work runs outside the mission lock, so a hung push
// never blocks hold, cancel or admission; the result is recorded only if the
// same candidate is still current. Pushing the same commit again and finding
// an existing pull request make a retry after a crash harmless.
func (b *Bench) publishMissionPulls(ctx context.Context, s missionv2.State, c missionv2.Candidate) error {
	for _, pull := range c.Pulls {
		if pull.Number != 0 {
			continue
		}
		current := func(st missionv2.State) bool {
			return !st.Held && st.Status == "approved" && st.Candidate != nil && st.Candidate.ID == c.ID && st.Candidate.Digest == c.Digest
		}
		if st, err := b.Planned.Get(s.ID); err != nil || !current(st) {
			return missionv2.ErrConflict
		}
		published, err := b.publishMissionPull(ctx, s, c, pull)
		if err != nil {
			return err
		}
		_, err = b.Planned.Change(s.ID, "kernel", "publish/"+c.ID+"/"+pull.Member, pull, func(st missionv2.State) (missionv2.Event, error) {
			if !current(st) {
				return missionv2.Event{}, missionv2.ErrConflict
			}
			link := workitems.Link{Ref: workitems.GitHubRef(published.Repository, published.Number), Role: workitems.RoleDelivers, Source: workitems.SourceBranch, Workspace: c.Workspace, Member: published.Member, Session: s.Head, Conversation: s.Head}
			if _, err := b.storeItemLink(link, c.ID); err != nil {
				return missionv2.Event{}, err
			}
			for i, p := range st.Candidate.Pulls {
				if p.Member == published.Member {
					st.Candidate.Pulls[i] = published
				}
			}
			return missionv2.Event{Type: "candidate.publication", Candidate: st.Candidate}, nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (b *Bench) publishMissionPull(ctx context.Context, s missionv2.State, c missionv2.Candidate, pull missionv2.Pull) (missionv2.Pull, error) {
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	ws, err := b.Collections.Get(c.Workspace)
	if err != nil {
		return pull, err
	}
	var path, branch string
	for _, m := range ws.Members {
		if m.Name == pull.Member {
			path, branch = m.Path, m.Branch
			break
		}
	}
	if path == "" || !strings.EqualFold(b.githubOrigin(ctx, path), pull.Repository) {
		return pull, errors.New("candidate origin changed")
	}
	if b.GitHub == nil || b.GitHubPulls == nil {
		return pull, errors.New("connect GitHub to complete publication")
	}
	err = b.GitHub.WithCredential(ctx, func(token string) error {
		pr, err := b.GitHubPulls.PullRequestStatus(ctx, token, pull.Repository, pull.Branch)
		if err != nil {
			return err
		}
		if pr.DefaultBranch == pull.Branch {
			return errors.New("refusing to publish the default branch")
		}
		if !pr.Found {
			push := b.PushReviewedBranch
			if push == nil {
				push = gitpublish.Git{}.PushReviewed
			}
			if _, err = push(ctx, path, token, branch, pull.Head, pull.Branch); err != nil {
				return err
			}
			body := fmt.Sprintf("Mission %s\n\nCandidate %s\nMember %s at %s", s.ID, c.Digest, pull.Member, pull.Head)
			if pull.IssueReference != "" {
				body += "\n\n" + pull.IssueReference
			}
			pr, err = b.GitHubPulls.CreatePullRequest(ctx, token, pull.Repository, github.NewPullRequest{Head: pull.Branch, Title: s.Title, Body: body})
			if err != nil {
				return err
			}
		}
		if !pr.Found || pr.State != "open" || pr.HeadSHA != pull.Head || pr.Number <= 0 {
			return errors.New("GitHub has not confirmed the open pull request at the candidate commit")
		}
		pull.Number, pull.URL, pull.Checks = pr.Number, pr.URL, pr.ChecksState
		return nil
	})
	return pull, err
}

// ConfirmMissionPulls reads every PR in the same acceptance operation. A cached
// success from the branch's previous head cannot satisfy current delivery.
func (b *Bench) ConfirmMissionPulls(ctx context.Context, c *missionv2.Candidate, gates []missionv2.DeliveryGate) error {
	if len(c.Pulls) == 0 || b.GitHub == nil || b.GitHubPulls == nil {
		return errors.New("publish the candidate and connect GitHub before acceptance")
	}
	required := make(map[string]missionv2.DeliveryGate)
	for _, gate := range gates {
		required[gate.Member] = gate
	}
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	return b.GitHub.WithCredential(ctx, func(token string) error {
		for i, p := range c.Pulls {
			if p.Number == 0 {
				return errors.New("candidate publication is still pending")
			}
			reader, ok := b.GitHubPulls.(interface {
				PullRequestByNumber(context.Context, string, string, int64) (github.PullRequestStatus, error)
				DeliveryEvidence(context.Context, string, string, string, string, string) (string, error)
			})
			gate, mustMerge := required[p.Member]
			var status github.PullRequestStatus
			var err error
			if ok {
				status, err = reader.PullRequestByNumber(ctx, token, p.Repository, p.Number)
			} else if mustMerge {
				return errors.New("GitHub delivery verification is unavailable")
			} else {
				status, err = b.GitHubPulls.PullRequestStatus(ctx, token, p.Repository, p.Branch)
			}
			if err != nil {
				return err
			}
			if !status.Found || status.Number != p.Number || status.HeadSHA != p.Head || status.ChecksState != "success" || status.ReviewDecision == "changes_requested" {
				return fmt.Errorf("%s#%d needs passing CI on %s", p.Repository, p.Number, p.Head)
			}
			if mustMerge && status.State != "merged" {
				return fmt.Errorf("waiting for %s#%d to merge", p.Repository, p.Number)
			}
			if status.State == "merged" {
				if status.MergeCommit == "" || status.Base == "" || status.Base != status.DefaultBranch {
					return fmt.Errorf("%s#%d needs a confirmed merge into the default branch", p.Repository, p.Number)
				}
				proof := "Merged into " + status.Base + " at " + status.MergeCommit
				if gate.ReleaseTag != "" || gate.Environment != "" {
					receipt, err := reader.DeliveryEvidence(ctx, token, p.Repository, status.MergeCommit, gate.ReleaseTag, gate.Environment)
					if err != nil {
						return fmt.Errorf("%s#%d: %w", p.Repository, p.Number, err)
					}
					proof += " · " + receipt
				}
				c.Pulls[i].DeliveryEvidence = proof
			} else if status.State != "open" {
				return fmt.Errorf("%s#%d closed without merging", p.Repository, p.Number)
			}
			c.Pulls[i].Checks = status.ChecksState
			delete(required, p.Member)
		}
		if len(required) > 0 {
			return errors.New("missing required pull request")
		}
		return nil
	})
}
