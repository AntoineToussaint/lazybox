package github

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	sdk "github.com/google/go-github/v93/github"
)

type DiscussionEntry struct {
	Key, Version, Author, Body, URL, Path, State, Timestamp string
	Root                                                    int64
}
type DiscussionPage struct {
	Entries     []DiscussionEntry
	Next        int
	Description string
	Labels      []string
}

func discussionEntry(kind string, id int64, author, body, url, state string, stamp sdk.Timestamp) DiscussionEntry {
	return DiscussionEntry{Key: fmt.Sprintf("%s/%d", kind, id), Version: fmt.Sprintf("%x", sha256.Sum256([]byte(body+"\x00"+state+"\x00"+stamp.Time.String()))), Author: author, Body: body, URL: url, State: state, Timestamp: stamp.UTC().Format(time.RFC3339)}
}

// Discussion reads one GitHub page. Sections have independent cursors so long
// conversations and reviews can be browsed through to their last entry.
func (c *Client) Discussion(ctx context.Context, token, repository string, number int64, section string, page int) (DiscussionPage, error) {
	var out DiscussionPage
	owner, name, err := splitName(repository)
	if err != nil {
		return out, err
	}
	client, err := c.client(token)
	if err != nil {
		return out, err
	}
	if page < 1 {
		return out, errors.New("invalid discussion page")
	}
	opt := sdk.ListOptions{Page: page, PerPage: 30}
	var resp *sdk.Response
	switch section {
	case "overview":
		pr, r, e := client.PullRequests.Get(ctx, owner, name, int(number))
		if e != nil {
			return out, apiError(e, r)
		}
		out.Description = pr.GetBody()
		for _, label := range pr.Labels {
			out.Labels = append(out.Labels, label.GetName())
		}
	case "conversation":
		rows, r, e := client.Issues.ListComments(ctx, owner, name, int(number), &sdk.IssueListCommentsOptions{ListOptions: opt})
		if e != nil {
			return out, apiError(e, r)
		}
		resp = r
		for _, v := range rows {
			out.Entries = append(out.Entries, discussionEntry(section, v.GetID(), v.GetUser().GetLogin(), v.GetBody(), v.GetHTMLURL(), "", v.GetUpdatedAt()))
		}
	case "reviews":
		rows, r, e := client.PullRequests.ListReviews(ctx, owner, name, int(number), &opt)
		if e != nil {
			return out, apiError(e, r)
		}
		resp = r
		for _, v := range rows {
			out.Entries = append(out.Entries, discussionEntry(section, v.GetID(), v.GetUser().GetLogin(), v.GetBody(), v.GetHTMLURL(), v.GetState(), v.GetSubmittedAt()))
		}
	case "inline":
		rows, r, e := client.PullRequests.ListComments(ctx, owner, name, int(number), &sdk.PullRequestListCommentsOptions{ListOptions: opt})
		if e != nil {
			return out, apiError(e, r)
		}
		resp = r
		for _, v := range rows {
			entry := discussionEntry(section, v.GetID(), v.GetUser().GetLogin(), v.GetBody(), v.GetHTMLURL(), "", v.GetUpdatedAt())
			entry.Path = v.GetPath()
			if line := v.GetLine(); line > 0 {
				entry.Path += fmt.Sprintf(":%d", line)
			}
			entry.Root = v.GetInReplyTo()
			if entry.Root == 0 {
				entry.Root = v.GetID()
			}
			out.Entries = append(out.Entries, entry)
		}
	case "commits":
		rows, r, e := client.PullRequests.ListCommits(ctx, owner, name, int(number), &opt)
		if e != nil {
			return out, apiError(e, r)
		}
		resp = r
		for _, v := range rows {
			out.Entries = append(out.Entries, DiscussionEntry{Key: v.GetSHA(), Author: v.GetCommit().GetAuthor().GetName(), Body: v.GetCommit().GetMessage(), URL: v.GetHTMLURL()})
		}
	default:
		return out, errors.New("unknown discussion section")
	}
	if resp != nil {
		out.Next = resp.NextPage
	}
	return out, nil
}

// RejectedReply indicates GitHub confirmed the comment was not published.
type RejectedReply struct{ Cause error }

func (e *RejectedReply) Error() string { return e.Cause.Error() }
func (e *RejectedReply) Unwrap() error { return e.Cause }

func replyError(err error, response *sdk.Response) error {
	cause := writeError(err, response)
	if response != nil && response.Response != nil {
		switch response.StatusCode {
		case 400, 401, 403, 404, 405, 409, 410, 422, 429:
			return &RejectedReply{Cause: cause}
		}
	}
	return cause
}

func (c *Client) Reply(ctx context.Context, token, repository string, number, root int64, body string) (string, error) {
	owner, name, err := splitName(repository)
	if err != nil {
		return "", err
	}
	client, err := c.client(token)
	if err != nil {
		return "", err
	}
	if root != 0 {
		row, r, e := client.PullRequests.CreateCommentInReplyTo(ctx, owner, name, int(number), body, root)
		if e != nil {
			return "", replyError(e, r)
		}
		return row.GetHTMLURL(), nil
	}
	row, r, e := client.Issues.CreateComment(ctx, owner, name, int(number), sdk.IssueCommentRequest{Body: body})
	if e != nil {
		return "", replyError(e, r)
	}
	return row.GetHTMLURL(), nil
}

// changeImpacts reads the user-selected tags in the Lazybox PR description.
func changeImpacts(body string) []string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) != "## Change impact" {
			continue
		}
		for _, row := range lines[i+1:] {
			if strings.TrimSpace(row) == "" {
				continue
			}
			var tags []string
			for _, value := range strings.Split(row, " · ") {
				tag := strings.Trim(strings.TrimSpace(value), "`")
				switch tag {
				case "New interface", "Behavior change", "Breaking change", "Migration", "Internal change":
					tags = append(tags, tag)
				}
			}
			return tags
		}
	}
	return nil
}
