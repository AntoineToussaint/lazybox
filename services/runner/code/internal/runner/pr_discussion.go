package runner

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	items "github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
)

type discussionAPI interface {
	Discussion(context.Context, string, string, int64, string, int) (github.DiscussionPage, error)
	Reply(context.Context, string, string, int64, int64, string) (string, error)
}

func (b *Bench) discussionTarget(workspace string, ref items.Ref) (string, int64, error) {
	repo, num, ok := items.ParseGitHubKey(ref.Key)
	if !ok || ref.Provider != "github" || workspace == "" {
		return "", 0, errors.New("invalid GitHub pull request")
	}
	link, err := b.DeliveredLink(workspace, ref)
	if err != nil {
		return "", 0, err
	}
	if link.Deleted || link.Item.Kind != items.KindPullRequest {
		return "", 0, errors.New("workspace does not deliver this pull request")
	}
	return repo, num, nil
}
func (b *Bench) ReadDiscussion(ctx context.Context, workspace string, ref items.Ref, section string, page int) (out github.DiscussionPage, err error) {
	repo, n, err := b.discussionTarget(workspace, ref)
	if err != nil {
		return out, err
	}
	api, ok := b.GitHubPulls.(discussionAPI)
	if !ok {
		return out, errors.New("PR discussions unavailable")
	}
	err = b.githubCredential(ctx, func(token string) error {
		var err error
		out, err = api.Discussion(ctx, token, repo, n, section, page)
		return err
	})
	return
}

var commentKey = regexp.MustCompile(`^(conversation|reviews|inline)/[1-9][0-9]*$`)
var commentVersion = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (b *Bench) MarkDiscussion(workspace string, ref items.Ref, key, version string, read bool) error {
	if _, _, err := b.discussionTarget(workspace, ref); err != nil {
		return err
	}
	if !commentKey.MatchString(key) || !commentVersion.MatchString(version) {
		return errors.New("invalid comment revision")
	}
	return b.WorkItems().MarkComment(ref, key, version, read)
}
func (b *Bench) ReplyToDiscussion(ctx context.Context, workspace string, ref items.Ref, root int64, body, operation string) (string, error) {
	repo, n, err := b.discussionTarget(workspace, ref)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(body) == "" || len(body) > 65536 || root < 0 || operation == "" || len(operation) > 128 {
		return "", errors.New("invalid PR reply")
	}
	api, ok := b.GitHubPulls.(discussionAPI)
	if !ok {
		return "", errors.New("PR discussions unavailable")
	}
	return onceAction(ctx, b.History, []string{"pr-reply", workspace, ref.ID(), strconv.FormatInt(root, 10), operation, body}, func(start func()) (string, error) {
		var url string
		err := b.githubCredential(ctx, func(token string) error {
			var err error
			url, err = api.Reply(ctx, token, repo, n, root, body)
			// The reservation already exists. Keep it on success or uncertainty.
			var rejected *github.RejectedReply
			if !errors.As(err, &rejected) {
				start()
			}
			return err
		})
		return url, err
	})
}
