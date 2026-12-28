package linear

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestLinearMovedIssue(t *testing.T) {
	p, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p.current = credential{"key", "acme", "org-id"}
	key, ok := p.Resolve("https://linear.app/acme/issue/OLD-1/refund")
	if !ok {
		t.Fatal("old link not resolved")
	}
	moved := strings.Replace(issue, `"identifier"`, `"id":"stable-id","previousIdentifiers":["OLD-1"],"identifier"`, 1)
	for _, test := range []struct {
		viewer, issue string
		want          bool
	}{
		{viewer, moved, true},
		{viewer, issue, false},
		{strings.Replace(viewer, "org-id", "other", 1), moved, false},
		{viewer, strings.Replace(moved, "/acme/", "/other/", 1), false},
	} {
		p.client.Transport = roundTrip(func(*http.Request) *http.Response { return response(200, `{"data":{`+test.viewer+","+test.issue+`}}`) })
		d, err := p.Get(context.Background(), key, 0)
		if !test.want {
			if err == nil {
				t.Fatal("accepted unverified alias")
			}
			continue
		}
		if err != nil || d.Item.Ref.Key != "acme/PAY-42" || !strings.Contains(d.Wire().Context, "acme/PAY-42") {
			t.Fatal(d, err)
		}
		if !strings.Contains(issueQuery, "previousIdentifiers") {
			t.Fatal("missing identifier history")
		}
	}
}
