package linear

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestLinearOriginScopesChildren(t *testing.T) {
	p, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p.current = credential{"private", "acme", "org-id"}
	calls := 0
	child := strings.ReplaceAll(issueNode, "PAY-42", "PAY-99")
	p.client.Transport = roundTrip(func(r *http.Request) *http.Response {
		calls++
		var req struct {
			Query     string
			Variables map[string]string
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Query != originQuery || strings.Contains(req.Query, "comments") || req.Variables["id"] != "PAY-42" || req.Variables["after"] != "after" {
			t.Fatal(req)
		}
		return response(200, `{"data":{`+viewer+`,"issue":{"identifier":"PAY-42","title":"Parent","url":"https://linear.app/acme/issue/PAY-42","children":{"nodes":[`+child+`],"pageInfo":{"hasNextPage":true,"endCursor":"next"}}}}}`)
	})
	ctx := context.Background()
	if _, err = p.ReadOrigin(ctx, "other/PAY-42", ""); err == nil || calls != 0 {
		t.Fatal("allowed foreign workspace")
	}
	page, err := p.ReadOrigin(ctx, "acme/PAY-42", "after")
	if err != nil || page.Next != "next" || len(page.Children) != 1 || !strings.Contains(page.Children[0], "acme/PAY-99") || !strings.Contains(page.Children[0], "> Second") || strings.Contains(page.Children[0], "Investigate") || !strings.Contains(page.Context, "Parent") {
		t.Fatal(page, err)
	}
	child = strings.Replace(child, "/acme/", "/foreign/", 1)
	if _, err = p.ReadOrigin(ctx, "acme/PAY-42", "after"); err == nil {
		t.Fatal("accepted foreign child")
	}
}
