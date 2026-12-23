package linear

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) *http.Response

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }
func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

const viewer = `"viewer":{"organization":{"id":"org-id","urlKey":"acme"}}`
const issue = `"issue":` + issueNode
const issueNode = `{"identifier":"PAY-42","title":"Refund","url":"https://linear.app/acme/issue/PAY-42/refund","state":{"type":"started","name":"In progress"},"description":"First\nSecond","comments":{"nodes":[{"body":"Latest"},{"body":"Investigate","user":{"name":"Ana"}}]}}`

func TestLinearLookup(t *testing.T) {
	root := t.TempDir()
	p, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	fake := roundTrip(func(r *http.Request) *http.Response {
		if r.Method != "POST" || r.URL.String() != "https://api.linear.app/graphql" || r.Header.Get("Authorization") != "private-key" {
			t.Fatal("unexpected request")
		}
		var req struct {
			Query     string
			Variables map[string]any
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || !strings.HasPrefix(req.Query, "query ") || strings.Contains(req.Query, "mutation") {
			t.Fatal("expected read only query")
		}
		if strings.Contains(req.Query, "Connection") {
			return response(200, `{"data":{`+viewer+`}}`)
		}
		if req.Variables["id"] != "PAY-42" || !strings.Contains(req.Query, "comments(first:") {
			t.Fatal(req.Variables)
		}
		return response(200, `{"data":{`+viewer+","+issue+`}}`)
	})
	p.client.Transport = fake
	if err = p.Connect(ctx, " private-key "); err != nil {
		t.Fatal(err)
	}
	if err = p.Connect(ctx, "private-key"); err == nil {
		t.Fatal("replaced connection")
	}
	info, err := os.Stat(p.store.Path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	p, err = Open(root)
	if err != nil || p.Workspace() != "acme" {
		t.Fatal(err)
	}
	p.client.Transport = fake
	for _, value := range []string{"pay-42", "https://linear.app/acme/issue/PAY-42/refund?x=1"} {
		key, ok := p.Resolve(value)
		if !ok || key != "acme/PAY-42" {
			t.Fatal(key)
		}
		page, err := p.Search(ctx, value, "", "")
		if err != nil || len(page.Items) != 1 || page.Items[0].Ref.Key != key {
			t.Fatal(page, err)
		}
	}
	for _, value := range []string{"PAY-0", "PAY-42 extra", "https://linear.app.evil/acme/issue/PAY-42", "https://linear.app/other/issue/PAY-42", "http://linear.app/acme/issue/PAY-42"} {
		if _, ok := p.Resolve(value); ok {
			t.Fatal(value)
		}
	}
	if _, err := p.Get(ctx, "other/PAY-42", 1); err == nil {
		t.Fatal("foreign item")
	}
	d, err := p.Get(ctx, "acme/PAY-42", 10)
	if err != nil || d.Item.State.Category != "started" || len(d.Comments) != 2 || d.Comments[0].Body != "Investigate" || !strings.Contains(d.Wire().Context, "> Investigate") || strings.Contains(d.Wire().ContextWithoutComments, "Investigate") {
		t.Fatal(d, err)
	}
	if err = p.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Get(ctx, "acme/PAY-42", 0); err == nil {
		t.Fatal("read after disconnect")
	}
	p, err = Open(root)
	if err != nil || p.Workspace() != "" {
		t.Fatal(err)
	}
}

func TestLinearFailures(t *testing.T) {
	p, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range []*http.Response{response(401, "secret"), response(429, "secret"), response(200, `{"data":{`+viewer+`},"errors":[{"message":"secret"}]}`), response(200, strings.Repeat("x", 2<<20+1)), response(307, "")} {
		calls := 0
		p.client.Transport = roundTrip(func(r *http.Request) *http.Response {
			calls++
			result.Header.Set("Location", "https://other.invalid/")
			return result
		})
		if err = p.Connect(context.Background(), "secret"); err == nil || strings.Contains(err.Error(), "secret") || p.Workspace() != "" || calls != 1 {
			t.Fatal(err, calls)
		}
	}
}

func TestLinearSearch(t *testing.T) {
	p, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p.current = credential{"key", "acme", "org-id"}
	cursor := strings.Repeat("a", 100)
	for _, test := range []struct {
		query, scope, after string
		mine                bool
	}{
		{"", "", "", true}, {"ReFund", "all", "", false}, {"refund", "mine", cursor, true},
	} {
		p.client.Transport = roundTrip(func(r *http.Request) *http.Response {
			var req struct {
				Query     string
				Variables struct {
					After  string
					Filter struct {
						Title    struct{ ContainsIgnoreCase string }
						Assignee struct{ IsMe struct{ Eq bool } }
						State    struct{ Type struct{ Nin []string } }
					}
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			f := req.Variables.Filter
			if req.Query != searchQuery || req.Variables.After != test.after || f.Title.ContainsIgnoreCase != test.query || f.Assignee.IsMe.Eq != test.mine || strings.Join(f.State.Type.Nin, ",") != "completed,canceled,duplicate" {
				t.Fatal(req)
			}
			return response(200, `{"data":{`+viewer+`,"issues":{"nodes":[`+issueNode+`],"pageInfo":{"hasNextPage":`+strconv.FormatBool(test.after == "")+`,"endCursor":"`+cursor+`"}}}}`)
		})
		page, err := p.Search(context.Background(), test.query, test.scope, test.after)
		if err != nil || len(page.Items) != 1 || page.Items[0].Ref.Key != "acme/PAY-42" || (page.Next == cursor) != (test.after == "") {
			t.Fatal(page, err)
		}
	}
	p.client.Transport = roundTrip(func(r *http.Request) *http.Response {
		return response(200, `{"data":{`+viewer+`,"issues":{"nodes":[`+strings.Replace(issueNode, "/acme/", "/other/", 1)+`]}}}`)
	})
	if _, err = p.Search(context.Background(), "", "mine", ""); err == nil {
		t.Fatal("foreign result accepted")
	}
}

func TestLinearKeyShapedTitle(t *testing.T) {
	for _, body := range []string{`{"data":{` + viewer + `,"issue":null}}`, `{"errors":[{"message":"Entity not found: Issue","path":["issue"]}]}`, `{"errors":[{"message":"unauthorized"}]}`} {
		p, err := Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		p.current = credential{"key", "acme", "org-id"}
		p.client.Transport = roundTrip(func(r *http.Request) *http.Response {
			var req struct {
				Query     string
				Variables struct {
					Filter struct {
						Title struct{ ContainsIgnoreCase string }
					}
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			if req.Query == issueQuery {
				return response(200, body)
			}
			if req.Query != searchQuery || req.Variables.Filter.Title.ContainsIgnoreCase != "node-20" {
				t.Fatal(req)
			}
			return response(200, `{"data":{`+viewer+`,"issues":{"nodes":[`+issueNode+`]}}}`)
		})
		page, err := p.Search(context.Background(), "node-20", "all", "")
		if strings.Contains(body, "unauthorized") {
			if err == nil {
				t.Fatal("masked provider error")
			}
			continue
		}
		if err != nil || len(page.Items) != 1 {
			t.Fatal(page, err)
		}
	}
}

func TestLinearUnsafeFileCanBeReplaced(t *testing.T) {
	root := t.TempDir()
	p, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(p.store.Path, []byte(`{"Workspace":"acme","Organization":"org-id","Token":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(p.store.Path, 0644); err != nil {
		t.Fatal(err)
	}
	p, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if status := p.Status(); status.Workspace != "" || status.Problem == "" || strings.Contains(status.Problem, "secret") {
		t.Fatal(status)
	}
	p.client.Transport = roundTrip(func(*http.Request) *http.Response { return response(200, `{"data":{`+viewer+`}}`) })
	if err = p.Connect(context.Background(), "replacement"); err != nil {
		t.Fatal(err)
	}
	if status := p.Status(); status.Workspace != "acme" || status.Problem != "" {
		t.Fatal(status)
	}
}
