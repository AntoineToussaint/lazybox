package github

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadinessSeparatesReviewFromCI(t *testing.T) {
	p := PullRequestStatus{Author: "author", HeadSHA: "new", State: "open", Mergeable: true, MergeableState: "clean", ChecksState: "success", Checks: []Check{{Status: "completed", Conclusion: "success"}}, ReviewDecision: "approved"}
	r := reviewSignal{State: "APPROVED", AuthorAssociation: "MEMBER"}
	r.Author.Login = "alice"
	r.Author.Kind = "User"
	r.Commit.OID = p.HeadSHA
	s := reviewSnapshot{opinions: []reviewSignal{r}}
	check := func(want string) {
		t.Helper()
		for _, row := range s.checklist(p, nil, map[string]bool{"review": true}) {
			if !row.Passed {
				if want == "" || !strings.Contains(row.Detail, want) {
					t.Fatalf("unexpected blocker %+v", row)
				}
				return
			}
		}
		if want != "" {
			t.Fatalf("missing blocker %q", want)
		}
	}
	check("")
	s.opinions[0].Commit.OID = "old"
	check("requires")
	s.opinions[0] = r
	s.opinions[0].Author.Kind = "Bot"
	check("requires")
	s.opinions[0] = r
	s.opinions[0].Author.Login = "author"
	check("requires")
	s.opinions[0] = r
	s.opinions = append(s.opinions, reviewSignal{State: "CHANGES_REQUESTED", URL: "review"})
	check("re-review pending")
	s.opinions = s.opinions[:1]
	s.threads = []reviewThread{{IsOutdated: true}}
	check("awaiting author")
	r.Author.Login = p.Author
	s.threads[0].Comments.Nodes = []reviewSignal{r}
	check("still unresolved")
	s.threads[0].IsResolved = true
	check("")
}

func TestReviewSkillsFromBase(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ref") != "base" || !strings.HasSuffix(r.URL.Path, "/contents/.lazybox/review.json") {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `{"type":"file","encoding":"base64","content":"eyJza2lsbHMiOnsicmV2aWV3IjoiQ0kifX0="}`)
	}))
	defer server.Close()
	policy, err := NewAt(server.URL).reviewSkills(context.Background(), "token", "team/api", "base")
	if err != nil || policy["review"] != "CI" {
		t.Fatal(policy, err)
	}
	for _, invalid := range []string{"null", "{}", `{"skills":{"":"x"}}`, `{"skills":{},"extra":1}`, `{"skills":{}}{}`} {
		if _, err := parseReviewSkills(invalid); err == nil {
			t.Fatal(invalid)
		}
	}
	success := Check{Name: "CI", Status: "completed", Conclusion: "success"}
	for _, tc := range []struct {
		checks []Check
		pass   bool
	}{
		{nil, false}, {[]Check{success}, true}, {[]Check{success, success}, false}, {[]Check{{Name: "CI", Status: "completed", Conclusion: "skipped"}}, false},
	} {
		rows := (&reviewSnapshot{}).checklist(PullRequestStatus{Checks: tc.checks}, policy, nil)
		if got := rows[len(rows)-1]; got.Name != "skill review" || got.Passed != tc.pass {
			t.Fatal(got)
		}
	}
}

func TestReadinessReadsAuthorReplyAndRejectsMovedHead(t *testing.T) {
	head := "new"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/team/api":
			fmt.Fprint(w, `{"default_branch":"main"}`)
		case "/repos/team/api/pulls/7":
			fmt.Fprint(w, `{"number":7,"state":"open","mergeable":true,"mergeable_state":"clean","head":{"sha":"new"},"base":{"sha":"base"},"user":{"login":"author"}}`)
		case "/repos/team/api/pulls/7/reviews":
			fmt.Fprint(w, `[{"state":"CHANGES_REQUESTED","user":{"login":"alice"}}]`)
		case "/repos/team/api/commits/new/check-runs":
			fmt.Fprint(w, `{"total_count":1,"check_runs":[{"id":1,"name":"test","status":"completed","conclusion":"success"}]}`)
		case "/repos/team/api/commits/new/status":
			fmt.Fprint(w, `{"total_count":0,"statuses":[]}`)
		case "/repos/team/api/contents/.lazybox/review.json":
			http.NotFound(w, r)
		case "/graphql":
			fmt.Fprintf(w, `{"data":{"repository":{"pullRequest":{"headRefOid":%q,"baseRefOid":"base","latestOpinionatedReviews":{"nodes":[{"state":"CHANGES_REQUESTED","url":"https://github.com/team/api/pull/7#pullrequestreview-22"}]},"reviewThreads":{"nodes":[]}}}}}`, head)
		case "/repos/team/api/issues/7/comments":
			fmt.Fprint(w, `[{"user":{"login":"author"},"body":"Addressed https://github.com/team/api/pull/7#pullrequestreview-22"}]`)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c := NewAt(server.URL)
	_, rows, err := c.PullReadiness(context.Background(), "token", "team/api", 7)
	if err != nil || len(rows) < 3 || !rows[1].Passed || rows[2].Passed || !strings.Contains(rows[2].Detail, "re-review pending") {
		t.Fatal(rows, err)
	}
	head = "changed"
	if _, _, err := c.PullReadiness(context.Background(), "token", "team/api", 7); err == nil {
		t.Fatal("mixed revisions accepted")
	}
}
