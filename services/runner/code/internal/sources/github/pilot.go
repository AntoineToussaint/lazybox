package github

import (
	"context"
	"errors"
	"net/http"
)

type reviewSignal struct {
	ID, URL, AuthorAssociation, State string
	Author                            struct{ Login, Kind string }
	Commit                            struct{ OID string }
}

func (r reviewSignal) trusted() bool {
	return r.Author.Login != "" && (r.AuthorAssociation == "OWNER" || r.AuthorAssociation == "MEMBER" || r.AuthorAssociation == "COLLABORATOR")
}

type reviewThread struct {
	IsResolved, IsOutdated bool
	Comments               struct{ Nodes []reviewSignal }
}
type reviewSnapshot struct {
	head, base, viewer string
	opinions           []reviewSignal
	threads            []reviewThread
}

// PilotComments wakes only for trusted reviewers, never for the viewer's own replies.
func (c *Client) PilotComments(ctx context.Context, token, repo string, number int64) ([]string, error) {
	snapshot, err := c.reviewSignals(ctx, token, repo, number)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, r := range snapshot.opinions {
		if r.State == "CHANGES_REQUESTED" && r.trusted() && r.Author.Login != snapshot.viewer && r.ID != "" {
			ids = append(ids, "review:"+r.ID)
		}
	}
	for _, thread := range snapshot.threads {
		if thread.IsResolved || thread.IsOutdated {
			continue
		}
		for _, r := range thread.Comments.Nodes {
			if r.trusted() && r.Author.Login != snapshot.viewer && r.ID != "" {
				ids = append(ids, r.ID)
			}
		}
	}
	return ids, nil
}

func (c *Client) reviewSignals(ctx context.Context, token, repo string, number int64) (*reviewSnapshot, error) {
	owner, name, err := splitName(repo)
	if err != nil {
		return nil, err
	}
	client, err := c.client(token)
	if err != nil {
		return nil, err
	}
	const query = `query($owner:String!,$name:String!,$number:Int!,$cursor:String){
 viewer{login}
 repository(owner:$owner,name:$name){pullRequest(number:$number){
 headRefOid baseRefOid
 latestOpinionatedReviews(first:100){pageInfo{hasNextPage} nodes{id url state author{login kind:__typename} authorAssociation commit{oid}}}
 reviewThreads(first:100,after:$cursor){pageInfo{hasNextPage endCursor} nodes{isResolved isOutdated comments(last:1){nodes{id url author{login} authorAssociation}}}}
 }}}`
	var cursor any
	var snapshot *reviewSnapshot
	for range MaxPages {
		var out struct {
			Errors []struct{ Message string }
			Data   struct {
				Viewer     struct{ Login string }
				Repository struct {
					PullRequest *struct {
						HeadRefOid, BaseRefOid   string
						LatestOpinionatedReviews struct {
							PageInfo struct{ HasNextPage bool }
							Nodes    []reviewSignal
						}
						ReviewThreads struct {
							PageInfo struct {
								HasNextPage bool
								EndCursor   string
							}
							Nodes []reviewThread
						}
					}
				}
			}
		}
		req, err := client.NewRequest(ctx, http.MethodPost, "graphql", map[string]any{"query": query, "variables": map[string]any{"owner": owner, "name": name, "number": number, "cursor": cursor}})
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req, &out)
		if err != nil {
			return nil, apiError(err, resp)
		}
		if len(out.Errors) > 0 || out.Data.Repository.PullRequest == nil {
			return nil, errors.New("GitHub could not read review threads")
		}
		pr := out.Data.Repository.PullRequest
		if pr.LatestOpinionatedReviews.PageInfo.HasNextPage {
			return nil, errors.New("reviewer pagination limit reached")
		}
		if snapshot == nil {
			snapshot = &reviewSnapshot{head: pr.HeadRefOid, base: pr.BaseRefOid, viewer: out.Data.Viewer.Login, opinions: pr.LatestOpinionatedReviews.Nodes}
		} else if snapshot.head != pr.HeadRefOid || snapshot.base != pr.BaseRefOid {
			return nil, errors.New("pull request changed while reading reviews")
		}
		threads := pr.ReviewThreads
		snapshot.threads = append(snapshot.threads, threads.Nodes...)
		if !threads.PageInfo.HasNextPage {
			return snapshot, nil
		}
		cursor = threads.PageInfo.EndCursor
	}
	return nil, errors.New("review thread pagination limit reached")
}
