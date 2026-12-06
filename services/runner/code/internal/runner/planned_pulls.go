package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"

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
	return pulls, nil
}

func (b *Bench) publishMissionPulls(ctx context.Context, s missionv2.State, c missionv2.Candidate) error {
	for _, pull := range c.Pulls {
		if pull.Number != 0 {
			continue
		}
		_, err := b.Planned.Change(s.ID, "kernel", "publish/"+c.ID+"/"+pull.Member, pull, func(current missionv2.State) (missionv2.Event, error) {
			if current.Held || current.Status != "approved" || current.Candidate == nil || current.Candidate.ID != c.ID || current.Candidate.Digest != c.Digest {
				return missionv2.Event{}, missionv2.ErrConflict
			}
			ws, err := b.Collections.Get(c.Workspace)
			if err != nil {
				return missionv2.Event{}, err
			}
			var path, branch string
			for _, m := range ws.Members {
				if m.Name == pull.Member {
					path, branch = m.Path, m.Branch
					break
				}
			}
			if path == "" || !strings.EqualFold(b.githubOrigin(ctx, path), pull.Repository) {
				return missionv2.Event{}, errors.New("candidate origin changed")
			}
			if b.GitHub == nil || b.GitHubPulls == nil {
				return missionv2.Event{}, errors.New("connect GitHub to complete publication")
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
			if err != nil {
				return missionv2.Event{}, err
			}
			link := workitems.Link{Ref: workitems.GitHubRef(pull.Repository, pull.Number), Role: workitems.RoleDelivers, Source: workitems.SourceBranch, Workspace: c.Workspace, Member: pull.Member, Session: s.Head, Conversation: s.Head}
			if _, err = b.storeItemLink(link, c.ID); err != nil {
				return missionv2.Event{}, err
			}
			for i, p := range current.Candidate.Pulls {
				if p.Member == pull.Member {
					current.Candidate.Pulls[i] = pull
				}
			}
			return missionv2.Event{Type: "candidate.publication", Candidate: current.Candidate}, nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// ConfirmMissionPulls reads every PR in the same acceptance operation. A cached
// success from the branch's previous head cannot satisfy current delivery.
func (b *Bench) ConfirmMissionPulls(ctx context.Context, c missionv2.Candidate) error {
	if len(c.Pulls) == 0 || b.GitHub == nil || b.GitHubPulls == nil {
		return errors.New("publish the candidate and connect GitHub before acceptance")
	}
	return b.GitHub.WithCredential(ctx, func(token string) error {
		for _, p := range c.Pulls {
			if p.Number == 0 {
				return errors.New("candidate publication is still pending")
			}
			status, err := b.GitHubPulls.PullRequestStatus(ctx, token, p.Repository, p.Branch)
			if err != nil {
				return err
			}
			if !status.Found || status.Number != p.Number || status.State != "open" || status.HeadSHA != p.Head || status.ChecksState != "success" || status.ReviewDecision == "changes_requested" {
				return fmt.Errorf("%s#%d needs passing CI on %s", p.Repository, p.Number, p.Head)
			}
		}
		return nil
	})
}
