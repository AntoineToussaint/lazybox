package github_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
)

func TestDeliveryEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, tagSHA, deployed, state string
		draft, ok                     bool
	}{
		{"published and deployed", "abc", "abc", "success", false, true},
		{"draft", "abc", "abc", "success", true, false},
		{"tag moved", "old", "abc", "success", false, false},
		{"rollback", "abc", "old", "success", false, false},
		{"failure", "abc", "abc", "failure", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Error(r.Method)
				}
				switch r.URL.Path {
				case "/repos/team/api/releases/tags/v1":
					fmt.Fprintf(w, `{"tag_name":"v1","draft":%t,"published_at":"2025-01-01T00:00:00Z"}`, tc.draft)
				case "/repos/team/api/commits/refs/tags/v1":
					fmt.Fprint(w, tc.tagSHA)
				case "/repos/team/api/deployments":
					if r.URL.Query().Get("environment") != "prod" || r.URL.Query().Get("sha") != "" {
						t.Error(r.URL)
					}
					fmt.Fprintf(w, `[{"id":42,"environment":"prod","sha":%q}]`, tc.deployed)
				case "/repos/team/api/deployments/42/statuses":
					fmt.Fprintf(w, `[{"state":%q},{"state":"success"}]`, tc.state)
				default:
					t.Error(r.URL)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			got, err := github.NewAt(server.URL).DeliveryEvidence(context.Background(), "fixture", "team/api", "abc", "v1", "prod")
			if (err == nil) != tc.ok || tc.ok && (!strings.Contains(got, "v1") || !strings.Contains(got, "#42")) {
				t.Fatalf("evidence %q, err %v", got, err)
			}
		})
	}
}
