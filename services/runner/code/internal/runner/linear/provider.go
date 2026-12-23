// Package linear supplies read-only issues to the workspace picker.
package linear

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/connectionstore"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/workitems"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

type credential struct{ Token, Workspace, Organization string }
type Provider struct {
	mu      sync.RWMutex
	store   *connectionstore.FileStore
	client  *http.Client
	current credential
	problem string
}

func Open(root string) (*Provider, error) {
	store, err := connectionstore.NewFileStore(root, "linear")
	if err != nil {
		return nil, err
	}
	p := &Provider{store: store, client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	data, err := store.Load()
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	// Never install partially decoded or insecure credentials. Keep the store
	// available so a verified replacement can repair this optional connection.
	var saved credential
	if err != nil || json.Unmarshal(data, &saved) != nil || saved != (credential{}) && !saved.valid() {
		p.problem = "The saved Linear connection could not be loaded securely. Reconnect with a new key and revoke the old key in Linear."
		return p, nil
	}
	p.current = saved
	return p, nil
}

func (p *Provider) ID() string   { return "linear" }
func (p *Provider) Name() string { return "Linear" }
func (p *Provider) Status() *pb.LinearConnection {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return &pb.LinearConnection{Workspace: p.current.Workspace, Problem: p.problem}
}

func (p *Provider) Workspace() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.current.Workspace
}

var slug = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

func (c credential) valid() bool {
	return slug.MatchString(c.Workspace) && c.Organization != "" && c.Token != ""
}
func (p *Provider) save(c credential) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err = p.store.Save(data); err != nil {
		return errors.New("could not save Linear connection")
	}
	p.current = c
	p.problem = ""
	return nil
}

type organization struct{ ID, URLKey string }

func (p *Provider) Connect(ctx context.Context, token string) error {
	token = strings.TrimSpace(token)
	if len(token) == 0 || len(token) > 4096 || strings.ContainsAny(token, " \r\n\t") {
		return errors.New("enter a Linear personal API key")
	}
	var data struct {
		Viewer struct{ Organization organization }
	}
	if err := p.query(ctx, token, "query Connection { viewer { organization { id urlKey } } }", nil, &data); err != nil {
		return err
	}
	org := data.Viewer.Organization
	c := credential{token, org.URLKey, org.ID}
	if !c.valid() {
		return errors.New("could not verify Linear workspace")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current.Token != "" {
		return errors.New("disconnect Linear before changing accounts")
	}
	return p.save(c)
}
func (p *Provider) Disconnect() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.save(credential{})
}

var errIssueMissing = errors.New("Linear could not find this issue")

// Only fixed queries leave the Runner. Never return remote error text or headers.
func (p *Provider) query(ctx context.Context, token, query string, variables map[string]any, out any) error {
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.linear.app/graphql", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", token)
	req.Header.Set("Content-Type", "application/json")
	res, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("could not reach Linear")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403:
		return errors.New("Linear refused access. Check the personal API key and team permissions")
	case 429:
		return errors.New("Linear rate limit reached. Try again later")
	case 200, 400:
	default:
		return errors.New("Linear request failed. Check the connection and try again")
	}
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var response struct {
		Data   json.RawMessage
		Errors []struct {
			Message    string
			Path       []any
			Extensions struct{ Code string }
		}
	}
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &response) != nil {
		return errors.New("invalid or oversized Linear response")
	}
	if query == issueQuery && len(response.Errors) == 1 {
		failure := response.Errors[0]
		if len(failure.Path) == 1 && failure.Path[0] == "issue" && (failure.Message == "Entity not found: Issue" || failure.Extensions.Code == "NOT_FOUND") {
			return errIssueMissing
		}
	}
	if res.StatusCode != 200 || len(response.Errors) > 0 {
		return errors.New("Linear could not complete the query. Check the key and issue access")
	}
	if json.Unmarshal(response.Data, out) != nil {
		return errors.New("invalid Linear data")
	}
	return nil
}

var issueKey = regexp.MustCompile(`(?i)^[a-z][a-z0-9_]{0,31}-[1-9][0-9]{0,14}$`)
var issueURL = regexp.MustCompile(`(?i)^https://linear\.app/([a-z0-9_-]+)/issue/([a-z][a-z0-9_]*-[0-9]+)(?:[/?#][^\s]*)?$`)

// Qualify keys so changing the connected workspace never redirects an old link.
func resolve(value, workspace string) (string, bool) {
	if workspace == "" {
		return "", false
	}
	value = strings.TrimSpace(value)
	if m := issueURL.FindStringSubmatch(value); m != nil {
		if !strings.EqualFold(m[1], workspace) {
			return "", false
		}
		value = m[2]
	}
	if !issueKey.MatchString(value) {
		return "", false
	}
	return workspace + "/" + strings.ToUpper(value), true
}
func (p *Provider) Resolve(value string) (string, bool) { return resolve(value, p.Workspace()) }

const issueQuery = `query Issue($id: String!, $count: Int!) {
 viewer { organization { id urlKey } }
 issue(id: $id) {
 id previousIdentifiers identifier title url description updatedAt state { name type }
 creator { name } assignee { name }
 comments(first: $count) { nodes { body createdAt user { name } } }
 }
}`

func (p *Provider) Get(ctx context.Context, key string, comments int) (workitems.Detail, error) {
	var d workitems.Detail
	p.mu.RLock()
	c := p.current
	p.mu.RUnlock()
	if c.Token == "" {
		return d, errors.New("connect Linear in Settings → Repositories → Connections & folders")
	}
	id := strings.TrimPrefix(key, c.Workspace+"/")
	if id == key || !issueKey.MatchString(id) {
		return d, errors.New("expected a Linear issue from the connected workspace")
	}
	var data struct {
		Viewer struct{ Organization organization }
		Issue  *issueData
	}
	count := min(max(comments, 0), workitems.DefaultComments)
	if err := p.query(ctx, c.Token, issueQuery, map[string]any{"id": id, "count": max(1, count)}, &data); err != nil {
		return d, err
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	i := data.Issue
	if c != p.current || data.Viewer.Organization != (organization{c.Organization, c.Workspace}) {
		return d, errors.New("Linear connection changed. Reopen the issue")
	}
	if i == nil {
		return d, errIssueMissing
	}
	item, err := p.item(c, *i)
	if err != nil {
		return d, err
	}
	// Only accept aliases that Linear attributes to this issue in the verified organization.
	if !strings.EqualFold(i.Identifier, id) && (i.ID == "" || !slices.ContainsFunc(i.PreviousIdentifiers, func(previous string) bool { return strings.EqualFold(previous, id) })) {
		return d, errors.New("unexpected Linear issue")
	}
	d.Item = item
	d.Body = i.Description
	for _, comment := range i.Comments.Nodes {
		if len(d.Comments) >= count {
			break
		}
		d.Comments = append(d.Comments, &pb.ItemComment{Author: comment.User.Name, Body: comment.Body, CreatedAtUnixMillis: comment.CreatedAt.UnixMilli()})
	}
	// Linear returns the newest comments first. Work item quotes read oldest first.
	slices.Reverse(d.Comments)
	d.CommentCount = len(d.Comments)
	return d, nil
}

type issueData struct {
	ID                                  string
	PreviousIdentifiers                 []string
	Identifier, Title, URL, Description string
	UpdatedAt                           time.Time
	State                               struct{ Name, Type string }
	Creator, Assignee                   struct{ Name string }
	Comments                            struct {
		Nodes []struct {
			Body      string
			CreatedAt time.Time
			User      struct{ Name string }
		}
	}
}

func (p *Provider) item(c credential, i issueData) (*pb.Item, error) {
	canonical, ok := resolve(i.URL, c.Workspace)
	if !ok || !strings.HasPrefix(i.URL, "https://linear.app/") ||
		canonical != c.Workspace+"/"+strings.ToUpper(i.Identifier) || i.Title == "" {
		return nil, errors.New("Linear issue unavailable in this workspace")
	}
	category := "open"
	switch i.State.Type {
	case "started":
		category = "started"
	case "completed":
		category = "done"
	case "canceled", "duplicate":
		category = "closed"
	}
	item := &pb.Item{
		Ref: &pb.ItemRef{Provider: p.ID(), Key: canonical}, Kind: "issue",
		Title: i.Title, Url: i.URL, Author: i.Creator.Name,
		State:               &pb.ItemState{Category: category, Label: i.State.Name},
		UpdatedAtUnixMillis: i.UpdatedAt.UnixMilli(), ObservedAtUnixMillis: time.Now().UnixMilli(),
	}
	if i.Assignee.Name != "" {
		item.Assignees = []string{i.Assignee.Name}
	}

	return item, nil
}

const searchQuery = `query IssuePicker($filter: IssueFilter!, $after: String) {
 viewer { organization { id urlKey } }
 issues(first: 25, after: $after, filter: $filter, orderBy: updatedAt) {
   nodes {
     identifier title url updatedAt state { name type }
     creator { name } assignee { name }
   }
   pageInfo { hasNextPage endCursor }
 }
}`

func (p *Provider) Search(ctx context.Context, query, scope, cursor string) (*pb.ItemPage, error) {
	p.mu.RLock()
	c := p.current
	p.mu.RUnlock()
	if c.Token == "" {
		return nil, errors.New("connect Linear in Settings → Repositories → Connections & folders")
	}
	query = strings.TrimSpace(query)
	if key, ok := resolve(query, c.Workspace); ok {
		d, err := p.Get(ctx, key, 0)
		if err == nil {
			return &pb.ItemPage{Items: []*pb.Item{d.Item}}, nil
		}
		// A bare key may be a title like node-20. Never reinterpret a URL or a failed connection.
		if !issueKey.MatchString(query) || !errors.Is(err, errIssueMissing) {
			return nil, err
		}
	}
	if strings.Contains(query, "://") {
		return nil, errors.New("enter a Linear issue link from the connected workspace")
	}
	filter := map[string]any{
		"state": map[string]any{"type": map[string]any{"nin": []string{"completed", "canceled", "duplicate"}}},
	}
	switch scope {
	case "", workitems.ScopeMine:
		filter["assignee"] = map[string]any{"isMe": map[string]bool{"eq": true}}
	case workitems.ScopeAll:
	default:
		return nil, errors.New("choose assigned or all Linear issues")
	}
	if query != "" {
		filter["title"] = map[string]string{"containsIgnoreCase": query}
	}
	variables := map[string]any{"filter": filter}
	if cursor != "" {
		variables["after"] = cursor
	}
	var data struct {
		Viewer struct{ Organization organization }
		Issues *struct {
			Nodes    []issueData
			PageInfo struct {
				HasNextPage bool
				EndCursor   string
			}
		}
	}
	if err := p.query(ctx, c.Token, searchQuery, variables, &data); err != nil {
		return nil, err
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if c != p.current || data.Viewer.Organization != (organization{c.Organization, c.Workspace}) {
		return nil, errors.New("Linear connection changed. Reopen the picker")
	}
	if data.Issues == nil {
		return nil, errors.New("invalid Linear issue list")
	}
	page := &pb.ItemPage{}
	for _, issue := range data.Issues.Nodes {
		item, err := p.item(c, issue)
		if err != nil {
			return nil, err
		}
		page.Items = append(page.Items, item)
	}
	if info := data.Issues.PageInfo; info.HasNextPage {
		if info.EndCursor == "" || info.EndCursor == cursor || len(info.EndCursor) > 2048 {
			return nil, errors.New("invalid Linear page cursor")
		}
		page.Next = info.EndCursor
	}
	return page, nil
}
