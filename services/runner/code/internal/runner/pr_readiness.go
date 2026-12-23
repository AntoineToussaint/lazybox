package runner

import (
	"context"
	"errors"
	"fmt"

	items "github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
)

type readinessReader interface {
	PullReadiness(context.Context, string, string, int64) (github.PullRequestStatus, []github.ReadinessCheck, error)
}

// PullReadiness uses the delivered item, including when another branch of a
// stack is checked out. Never report another member's review as evidence.
func (b *Bench) PullReadiness(ctx context.Context, workspace string, ref items.Ref) (repo string, p github.PullRequestStatus, checks []github.ReadinessCheck, err error) {
	repo, n, err := b.discussionTarget(workspace, ref)
	if err != nil {
		return
	}
	link, err := b.DeliveredLink(workspace, ref)
	if err != nil {
		return
	}
	api, ok := b.githubItems().(readinessReader)
	if !ok {
		err = errors.New("GitHub readiness unavailable")
		return
	}
	err = b.githubCredential(ctx, func(token string) error {
		var e error
		p, checks, e = api.PullReadiness(ctx, token, repo, n)
		return e
	})
	if err != nil {
		return
	}
	if link.Member != "" && b.Reviews != nil {
		rv, e := b.Reviews.Load(workspace)
		if e != nil {
			err = e
			return
		}
		checks = append(checks, nativeReadiness(rv, link.Member, p.HeadSHA))
	}
	return
}

func nativeReadiness(rv reviews.Review, member, head string) github.ReadinessCheck {
	active := map[string]bool{}
	running := false
	incomplete := false
	for _, run := range rv.Runs {
		for _, input := range run.Input {
			if input.Member == member && input.Head == head {
				active[run.ID] = true
				running = running || run.InProgress()
				incomplete = input.Skipped > 0 || run.State == reviews.RunFailed
				for _, check := range run.Verification {
					if !check.Test() && !reviews.VerificationComplete(run) {
						incomplete = true
						break
					}
				}
			}
		}
	}
	open := 0
	for _, c := range rv.Comments {
		if c.Member == member && (c.Head == head || active[c.ReviewID]) && c.Live() {
			open++
		}
	}
	return github.ReadinessCheck{Name: "workspace findings on this head", Passed: !running && !incomplete && open == 0, Detail: fmt.Sprintf("%d open, review running %t, latest review incomplete %t", open, running, incomplete)}
}
