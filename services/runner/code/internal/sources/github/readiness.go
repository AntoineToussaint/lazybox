package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	sdk "github.com/google/go-github/v93/github"
)

type ReadinessCheck struct {
	Name, Detail, URL string
	Passed            bool
}

// PullReadiness reads a single tracked PR on demand. Ordinary tracking and CI
// waits never pay for thread pagination, discussion history or policy lookup.
func (c *Client) PullReadiness(ctx context.Context, token, repo string, n int64) (PullRequestStatus, []ReadinessCheck, error) {
	p, err := c.PullRequestByNumber(ctx, token, repo, n)
	if err != nil {
		return p, nil, err
	}
	skills, err := c.reviewSkills(ctx, token, repo, p.BaseSHA)
	if err != nil {
		return p, nil, err
	}
	s, err := c.reviewSignals(ctx, token, repo, n)
	if err != nil {
		return p, nil, err
	}
	if p.HeadSHA == "" || p.HeadSHA != s.head || p.BaseSHA != s.base {
		return p, nil, errors.New("pull request changed while reading readiness")
	}
	replies := map[string]bool{}
	for _, r := range s.opinions {
		if r.State == "CHANGES_REQUESTED" && r.URL != "" {
			replies[r.URL] = false
		}
	}
	if len(replies) > 0 {
		page := 1
		for i := 0; page != 0; i++ {
			if i >= MaxPages {
				return p, nil, errors.New("discussion pagination limit reached")
			}
			d, err := c.Discussion(ctx, token, repo, n, "conversation", page)
			if err != nil {
				return p, nil, err
			}
			for _, entry := range d.Entries {
				if entry.Author != p.Author || p.Author == "" {
					continue
				}
				for url := range replies {
					if strings.Contains(entry.Body, url) {
						replies[url] = true
					}
				}
			}
			page = d.Next
		}
	}
	return p, s.checklist(p, skills, replies), nil
}

func (s *reviewSnapshot) checklist(p PullRequestStatus, skills map[string]string, replies map[string]bool) []ReadinessCheck {
	hasSuccess := slices.ContainsFunc(p.Checks, func(check Check) bool { return check.Status == "completed" && check.Conclusion == "success" })
	rows := []ReadinessCheck{
		{Name: "mergeability", Passed: p.State == "open" && !p.Draft && p.Mergeable && p.MergeableState == "clean", Detail: fmt.Sprintf("%s, draft %t, %s", p.State, p.Draft, p.MergeableState)},
		{Name: "CI", Passed: p.ChecksState == "success" && hasSuccess, Detail: p.ChecksState + " (requires a successful check)"},
	}
	approved := false
	for _, r := range s.opinions {
		switch r.State {
		case "APPROVED":
			if r.trusted() && r.Author.Login != p.Author && r.Author.Kind == "User" && r.Commit.OID == p.HeadSHA {
				approved = true
			}
		case "CHANGES_REQUESTED":
			detail := "changes requested, no linked author reply found"
			if replies[r.URL] {
				detail = "linked author comment found, re-review pending"
			}
			rows = append(rows, ReadinessCheck{Name: "review", Detail: detail, URL: r.URL})
		}
	}
	rows = append(rows, ReadinessCheck{Name: "independent approval on this head", Passed: approved && p.ReviewDecision == "approved", Detail: "requires a repository owner, member or collaborator"})
	open := 0
	for _, t := range s.threads {
		if t.IsResolved {
			continue
		}
		open++
		row := ReadinessCheck{Name: "thread", Detail: "unresolved, awaiting author response"}
		for _, last := range t.Comments.Nodes {
			row.URL = last.URL
			if last.Author.Login == p.Author && p.Author != "" {
				row.Detail = "author commented, still unresolved"
			}
		}
		rows = append(rows, row)
	}
	if open == 0 {
		rows = append(rows, ReadinessCheck{Name: "threads", Passed: true, Detail: "none unresolved"})
	}
	var names []string
	for name := range skills {
		names = append(names, name)
	}
	slices.Sort(names)
	if len(names) == 0 {
		rows = append(rows, ReadinessCheck{Name: "review policy", Passed: true, Detail: "no skill checks declared on base"})
	}
	for _, name := range names {
		count, success := 0, false
		for _, check := range p.Checks {
			if check.Name == skills[name] {
				count++
				success = check.Conclusion == "success" && check.Status == "completed"
			}
		}
		rows = append(rows, ReadinessCheck{Name: "skill " + name, Passed: count == 1 && success, Detail: "requires one successful check named " + skills[name]})
	}
	return rows
}

// Only the base commit may declare required checks. A PR cannot relax its own policy.
func (c *Client) reviewSkills(ctx context.Context, token, repo, base string) (map[string]string, error) {
	if base == "" {
		return nil, errors.New("missing pull request base SHA")
	}
	owner, name, err := splitName(repo)
	if err != nil {
		return nil, err
	}
	client, err := c.client(token)
	if err != nil {
		return nil, err
	}
	file, _, resp, err := client.Repositories.GetContents(ctx, owner, name, ".lazybox/review.json", &sdk.RepositoryContentGetOptions{Ref: base})
	if err != nil {
		if resp != nil && resp.StatusCode == 404 {
			return nil, nil
		}
		return nil, apiError(err, resp)
	}
	if file == nil || file.GetType() != "file" || file.GetSize() > 65536 {
		return nil, errors.New("expected .lazybox/review.json file up to 64 KiB")
	}
	body, err := file.GetContent()
	if err != nil {
		return nil, err
	}
	return parseReviewSkills(body)
}

func parseReviewSkills(body string) (map[string]string, error) {
	var policy struct {
		Skills map[string]string `json:"skills"`
	}
	dec := json.NewDecoder(strings.NewReader(body))
	dec.DisallowUnknownFields()
	if dec.Decode(&policy) != nil || dec.Decode(new(any)) != io.EOF || policy.Skills == nil {
		return nil, errors.New("invalid .lazybox/review.json, expected a skills map")
	}
	for skill, check := range policy.Skills {
		if strings.TrimSpace(skill) == "" || strings.TrimSpace(check) == "" {
			return nil, errors.New("empty review skill or check name")
		}
	}
	return policy.Skills, nil
}
