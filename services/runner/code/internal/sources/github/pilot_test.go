package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestPilotCommentsReadsCurrentTrustedThreads(t *testing.T) {
	pages := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/graphql" || r.Header.Get("Authorization") != "Bearer token" {
			t.Errorf("wrong GraphQL request: %s %s", r.Method, r.URL.Path)
		}
		var body struct{ Variables map[string]any }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		pages++
		nodes := []map[string]any{}
		add := func(id, user, association string, resolved, outdated bool) {
			nodes = append(nodes, map[string]any{"isResolved": resolved, "isOutdated": outdated, "comments": map[string]any{"nodes": []any{map[string]any{"id": id, "author": map[string]string{"login": user}, "authorAssociation": association}}}})
		}
		add(fmt.Sprint(pages), "reviewer", "MEMBER", false, false)
		add("resolved", "reviewer", "MEMBER", true, false)
		add("outdated", "reviewer", "MEMBER", false, true)
		add("own", "me", "OWNER", false, false)
		add("untrusted", "other", "NONE", false, false)
		if pages == 2 && body.Variables["cursor"] != "next" {
			t.Error("missing second page cursor")
		}
		threads := map[string]any{"nodes": nodes, "pageInfo": map[string]any{"hasNextPage": pages == 1, "endCursor": "next"}}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"viewer": map[string]string{"login": "me"}, "repository": map[string]any{"pullRequest": map[string]any{"reviewThreads": threads}}}})
	}))
	defer server.Close()
	ids, err := NewAt(server.URL).PilotComments(context.Background(), "token", "team/api", 7)
	if err != nil || !slices.Equal(ids, []string{"1", "2"}) {
		t.Fatalf("comments %v, %v", ids, err)
	}
}

func TestPilotCommentsIncludesStandaloneChangesRequested(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{"viewer":{"login":"me"},"repository":{"pullRequest":{"reviewThreads":{"nodes":[]},"latestOpinionatedReviews":{"nodes":[
 {"id":"R1","state":"CHANGES_REQUESTED","authorAssociation":"MEMBER","author":{"login":"reviewer"}},
 {"id":"R2","state":"APPROVED","authorAssociation":"OWNER","author":{"login":"other"}},
 {"id":"R3","state":"CHANGES_REQUESTED","authorAssociation":"NONE","author":{"login":"outside"}},
 {"id":"R4","state":"CHANGES_REQUESTED","authorAssociation":"OWNER","author":{"login":"me"}}]}}}}}`)
	}))
	defer server.Close()
	ids, err := NewAt(server.URL).PilotComments(context.Background(), "token", "team/api", 7)
	if err != nil || !slices.Equal(ids, []string{"review:R1"}) {
		t.Fatalf("signals %v, %v", ids, err)
	}
}
