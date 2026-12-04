package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestPullDiscussionSectionsAndReplyDestinations(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Error("missing auth")
		}
		if r.Method == "POST" {
			var payload struct {
				Body      string
				InReplyTo int64 `json:"in_reply_to"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Body != "posted" {
				t.Error(payload, err)
			}
			switch r.URL.Path {
			case "/repos/t/r/issues/3/comments":
				if payload.InReplyTo != 0 {
					t.Error(payload)
				}
			case "/repos/t/r/pulls/3/comments":
				if payload.InReplyTo != 45 {
					t.Error(payload)
				}
			default:
				t.Error(r.URL.Path)
			}
			fmt.Fprint(w, `{"html_url":"https://github.com/t/r/pull/3#posted"}`)
			return
		}
		switch r.URL.Path {
		case "/repos/t/r/pulls/3":
			fmt.Fprint(w, `{"body":"Description","labels":[{"name":"UX"}]}`)
		case "/repos/t/r/issues/3/comments":
			w.Header().Set("Link", fmt.Sprintf("<%s%s?page=2>; rel=\"next\"", server.URL, r.URL.Path))
			fmt.Fprint(w, `[{"id":23,"body":"hello","user":{"login":"alice"},"updated_at":"2026-01-02T00:00:00Z"}]`)
		case "/repos/t/r/pulls/3/comments":
			fmt.Fprint(w, `[{"id":50,"in_reply_to_id":45,"path":"a.go","line":4,"body":"reply"}]`)
		case "/repos/t/r/pulls/3/reviews":
			fmt.Fprint(w, `[{"id":3,"state":"APPROVED","body":"good"}]`)
		case "/repos/t/r/pulls/3/commits":
			fmt.Fprint(w, `[{"sha":"abc","commit":{"message":"fix: restore"}}]`)
		default:
			t.Error(r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := NewAt(server.URL)
	read := func(section string) DiscussionPage {
		t.Helper()
		v, err := client.Discussion(context.Background(), "token", "t/r", 3, section, 1)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if p := read("overview"); p.Description != "Description" || !slices.Equal(p.Labels, []string{"UX"}) {
		t.Fatal(p)
	}
	if p := read("conversation"); p.Next != 2 || p.Entries[0].Key != "conversation/23" || p.Entries[0].Author != "alice" {
		t.Fatal(p)
	}
	if c := read("inline").Entries[0]; c.Root != 45 || c.Path != "a.go:4" {
		t.Fatal(c)
	}
	if r := read("reviews").Entries[0]; r.State != "APPROVED" {
		t.Fatal(r)
	}
	if c := read("commits").Entries[0]; c.Body != "fix: restore" {
		t.Fatal(c)
	}
	for _, root := range []int64{0, 45} {
		url, err := client.Reply(context.Background(), "token", "t/r", 3, root, "posted")
		if err != nil || url == "" {
			t.Fatal(url, err)
		}
	}
}

func TestChangeImpacts(t *testing.T) {
	if got := changeImpacts("Description\r\n## Change impact\r\n\r\n`New interface` · `Behavior change`\r\n"); !slices.Equal(got, []string{"New interface", "Behavior change"}) {
		t.Fatal(got)
	}
}

func TestReplyDistinguishesRefusalsFromUnknownOutcomes(t *testing.T) {
	for _, status := range []int{403, 422, 429, 500, 503} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			fmt.Fprint(w, `{"message":"failed"}`)
		}))
		_, err := NewAt(server.URL).Reply(context.Background(), "token", "t/r", 3, 0, "reply")
		server.Close()
		var rejected *RejectedReply
		if err == nil || errors.As(err, &rejected) != (status < 500) {
			t.Fatalf("status %d: %v", status, err)
		}
	}
}
