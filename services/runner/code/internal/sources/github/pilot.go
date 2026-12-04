package github

import (
	"context"
	"errors"
	"net/http"
)

// PilotComments returns the newest comment on each unresolved, current thread.
// A reply by the authenticated account does not wake its own conversation.
func (c *Client) PilotComments(ctx context.Context, token, repo string, number int64) ([]string, error) {
	owner, name, err := splitName(repo)
	if err != nil {
		return nil, err
	}
	client, err := c.client(token)
	if err != nil {
		return nil, err
	}
	const query = `query($owner:String!,$name:String!,$number:Int!,$cursor:String){viewer{login} repository(owner:$owner,name:$name){pullRequest(number:$number){reviewThreads(first:100,after:$cursor){pageInfo{hasNextPage endCursor} nodes{isResolved isOutdated comments(last:1){nodes{id author{login} authorAssociation}}}}}}}`
	var cursor any
	var ids []string
	for range MaxPages {
		var out struct {
			Errors []struct{ Message string }
			Data   struct {
				Viewer     struct{ Login string }
				Repository struct {
					PullRequest *struct {
						ReviewThreads struct {
							PageInfo struct {
								HasNextPage bool
								EndCursor   string
							}
							Nodes []struct {
								IsResolved, IsOutdated bool
								Comments               struct {
									Nodes []struct {
										ID, AuthorAssociation string
										Author                struct{ Login string }
									}
								}
							}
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
		threads := out.Data.Repository.PullRequest.ReviewThreads
		for _, thread := range threads.Nodes {
			if thread.IsResolved || thread.IsOutdated {
				continue
			}
			for _, comment := range thread.Comments.Nodes {
				switch comment.AuthorAssociation {
				case "OWNER", "MEMBER", "COLLABORATOR":
					if comment.Author.Login != "" && comment.Author.Login != out.Data.Viewer.Login && comment.ID != "" {
						ids = append(ids, comment.ID)
					}
				}
			}
		}
		if !threads.PageInfo.HasNextPage {
			return ids, nil
		}
		cursor = threads.PageInfo.EndCursor
	}
	return nil, errors.New("review thread pagination limit reached")
}
