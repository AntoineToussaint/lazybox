package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitpublish"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	workitems "github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

// publishMission reuses Git publication, the PR client and tracked item observations.
// Replaying after the push or the POST looks up the PR by its feature branch.
func (b *Bench) publishMission(ctx context.Context, s *work.State, intent work.Event, a work.Action, actor work.Actor) error {
	t := s.Task(a.Task)
	if t == nil || t.Current() == nil || s.Origin == nil || s.Origin.Provider != "github" {
		return errors.New("delivery needs a worker and a GitHub issue")
	}
	repo, number, ok := workitems.ParseGitHubKey(s.Origin.Key)
	if !ok {
		return errors.New("invalid GitHub issue reference")
	}
	at := t.Current()
	_, p := s.ApprovedTaskPlan(at.Grant, t.ID)
	if p == nil || p.Contract == nil || t.Delivery.Verdict != "delivered" {
		return errors.New("the current candidate has no passing contract")
	}
	outcome, err := b.TaskDeliveryOutcome(s.ID, t.ID)
	if err != nil {
		return err
	}
	current, ok := outcome.Headline()
	if !ok || !current.Current || current.Verdict != "passed" {
		return errors.New("contract evidence is stale or failing on this candidate")
	}
	review := s.IntegrationReview(t)
	if review == nil || review.ContractDigest != p.Contract.Digest {
		return errors.New("the committed candidate needs a clean review")
	}
	workspace := at.Workspace
	heads := review.Revisions
	if len(p.Tasks) > 1 {
		cfg := s.Process.Snapshot.Integration
		combined := p.IntegrationCheck
		if len(combined) == 0 && cfg != nil {
			combined = cfg.Check
		}
		if len(combined) == 0 {
			return errors.New("multi-task delivery requires integration.check in the pinned process")
		}
		state, id, err := b.prepareCandidate(ctx, s.ID, a.Key+"/candidate", p.Plan, combined, actor, intent.ID)
		if err != nil {
			return err
		}
		if state.Candidate(id).State != "passed" && state.Candidate(id).State != "accepted" {
			return errors.New("combined candidate check failed")
		}
		if _, err = b.promoteCandidate(ctx, s.ID, id, actor, intent.ID); err != nil {
			return err
		}
		workspace = id
		heads = map[string]string{}
		for _, m := range state.Candidate(id).Members {
			heads[m.Name] = m.Commit
		}
	}
	ws, err := b.Collections.Get(workspace)
	if err != nil {
		return err
	}
	var member *collections.Member
	for i := range ws.Members {
		m := &ws.Members[i]
		if strings.EqualFold(b.githubOrigin(ctx, m.Path), repo) {
			if member != nil {
				return errors.New("several worktrees match the issue repository")
			}
			member = m
		}
	}
	if member == nil || heads[member.Name] == "" {
		return fmt.Errorf("reviewed candidate has no member for %s", repo)
	}
	head := heads[member.Name]
	destination := firstOf(s.Publication.Branch, member.Branch)
	if b.GitHubPulls == nil || b.GitHub == nil {
		return errors.New("connect GitHub to deliver the mission")
	}
	var status github.PullRequestStatus
	readAt := b.ItemReadStart()
	err = b.GitHub.WithCredential(ctx, func(token string) error {
		pr, err := b.GitHubPulls.PullRequestStatus(ctx, token, repo, destination)
		if err != nil {
			return err
		}
		if pr.DefaultBranch == destination || head == member.BaseCommit {
			return errors.New("delivery requires a changed feature branch")
		}
		if pr.Found && pr.State != "open" {
			return errors.New("the task branch has a closed pull request")
		}
		push := b.PushReviewedBranch
		if push == nil {
			push = gitpublish.Git{}.PushReviewed
		}
		if _, err = push(ctx, member.Path, token, member.Branch, head, destination); err != nil {
			return err
		}
		if !pr.Found {
			closing := s.Origin.ClosingReference
			if closing == "" {
				closing = fmt.Sprintf("Fixes #%d", number)
			}
			pr, err = b.GitHubPulls.CreatePullRequest(ctx, token, repo, github.NewPullRequest{Head: destination, Title: s.Title, Body: s.Brief + "\n\n" + closing})
		} else {
			pr, err = b.GitHubPulls.PullRequestStatus(ctx, token, repo, destination)
		}
		status = pr
		return err
	})
	if err != nil {
		return err
	}
	if !status.Found || status.HeadSHA != head {
		return errors.New("GitHub has not confirmed the reviewed head")
	}
	ref := workitems.GitHubRef(repo, status.Number)
	link := workitems.Link{Ref: ref, Role: workitems.RoleDelivers, Source: workitems.SourceBranch, Workspace: workspace, Member: member.Name, Conversation: at.Conversation, Session: at.Execution}
	if _, err = b.storeItemLink(link, at.ID); err != nil {
		return err
	}
	published := work.Publication{Branch: destination, Task: t.ID, Attempt: at.ID, Workspace: workspace, Member: member.Name, Repository: repo, Head: head, Number: status.Number, Ref: fmt.Sprintf("pr:%s#%d@%s", repo, status.Number, head)}
	if _, _, err = b.Work.Append(s.ID, work.Draft{Type: work.PullPublished, Subject: work.TaskSubject(t.ID), Actor: actor, CausedBy: intent.ID, Idempotency: a.Key + "/published", Evidence: []string{published.Ref}, Payload: published}); err != nil {
		return err
	}
	item := workitems.ItemOfStatus(repo, status, readAt)
	events, err := b.observeItems([]workitems.Observation{{Item: item, ReadAt: readAt, InvalidateETag: true}})
	if err != nil {
		return err
	}
	b.dispatchItemEvents(events)
	// A prior tracker read can already own this observation when publication is recovered.
	if latest, ok := b.WorkItems().Item(ref); ok {
		return b.recordPullRequest(link, latest)
	}
	return nil
}
