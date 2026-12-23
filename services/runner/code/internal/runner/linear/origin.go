package linear

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/workitems"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func (i issueData) matches(id string) bool {
	return strings.EqualFold(i.Identifier, id) || i.ID != "" && slices.ContainsFunc(i.PreviousIdentifiers, func(previous string) bool { return strings.EqualFold(previous, id) })
}

// Only the linked parent and its direct children. Comments remain subject to
// the person's choice in New task and are never requested by this query.
const originQuery = `query WorkspaceIssue($id: String!, $after: String) {
 viewer { organization { id urlKey } }
 issue(id: $id) {
   id previousIdentifiers identifier title url description updatedAt state { name type }
   children(first: 10, after: $after) {
     nodes { identifier title url description updatedAt state { name type } assignee { name } }
     pageInfo { hasNextPage endCursor }
   }
 }
}`

func (p *Provider) ReadOrigin(ctx context.Context, key, cursor string) (*pb.LinearOriginPage, error) {
	p.mu.RLock()
	c := p.current
	p.mu.RUnlock()
	id, ok := strings.CutPrefix(key, c.Workspace+"/")
	if c.Token == "" || !ok || !issueKey.MatchString(id) {
		return nil, errors.New("connect the issue’s Linear workspace in Settings → Integrations")
	}
	if len(cursor) > 2048 {
		return nil, errors.New("invalid Linear cursor")
	}
	vars := map[string]any{"id": id}
	if cursor != "" {
		vars["after"] = cursor
	}
	var data struct {
		Viewer struct{ Organization organization }
		Issue  struct {
			issueData
			Children *struct {
				Nodes    []issueData
				PageInfo struct {
					HasNextPage bool
					EndCursor   string
				}
			}
		}
	}
	if err := p.query(ctx, c.Token, originQuery, vars, &data); err != nil {
		return nil, err
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	parent := data.Issue
	if c != p.current || data.Viewer.Organization != (organization{c.Organization, c.Workspace}) || !parent.matches(id) || parent.Children == nil {
		return nil, errors.New("Linear could not verify the linked issue and its children")
	}
	quote := func(i issueData) (string, error) {
		item, err := p.item(c, i)
		if err != nil {
			return "", err
		}
		return workitems.Quote(workitems.Detail{Item: item, Body: i.Description}, false), nil
	}
	contextText, err := quote(parent.issueData)
	if err != nil {
		return nil, err
	}
	out := &pb.LinearOriginPage{Context: contextText}
	for _, child := range parent.Children.Nodes {
		text, err := quote(child)
		if err != nil {
			return nil, err
		}
		out.Children = append(out.Children, text)
	}
	if info := parent.Children.PageInfo; info.HasNextPage {
		if info.EndCursor == "" || info.EndCursor == cursor || len(info.EndCursor) > 2048 {
			return nil, errors.New("invalid Linear page cursor")
		}
		out.Next = info.EndCursor
	}
	return out, nil
}
