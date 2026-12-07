package artifacts

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func lessonsStarter(t *testing.T) map[string]any {
	t.Helper()
	body, err := Template("lessons")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// The starter is a valid document, and each broken rule is refused with its reason.
func TestLessonsAreParsedAndInvalidOnesRefusedWithAReason(t *testing.T) {
	body, _ := Template("lessons")
	doc, err := ParseLessons(body)
	if err != nil || len(doc.Proposals) != 2 || doc.Proposals[0].Target.Path != "api/AGENTS.md" || doc.Proposals[1].Section != "style" || doc.Proposals[0].Evidence[0].Turn != 42 {
		t.Fatalf("starter: %+v %v", doc, err)
	}
	first := func(d map[string]any) map[string]any { return d["proposals"].([]any)[0].(map[string]any) }
	cases := map[string]struct {
		change func(map[string]any)
		reason string
	}{
		"another schema":           {func(d map[string]any) { d["schema"] = "report.v1" }, "expected schema lessons.v1"},
		"unknown outcome":          {func(d map[string]any) { d["outcome"] = "maybe" }, "outcome is proposals, no-lessons or in-progress"},
		"no lessons with proposal": {func(d map[string]any) { d["outcome"] = "no-lessons" }, "outcome no-lessons has no proposals"},
		"proposals without any":    {func(d map[string]any) { d["proposals"] = []any{} }, "with none, the outcome is no-lessons"},
		"unknown field":            {func(d map[string]any) { first(d)["status"] = "accepted" }, "unknown field"},
		"duplicate id":             {func(d map[string]any) { d["proposals"].([]any)[1].(map[string]any)["id"] = "regenerate-after-proto" }, "proposal regenerate-after-proto appears twice"},
		"no edit":                  {func(d map[string]any) { first(d)["edit"] = map[string]any{"text": " "} }, "edit.text, the exact text to add, is required"},
		"no target":                {func(d map[string]any) { delete(first(d), "target") }, "names its target file"},
		"escaping target":          {func(d map[string]any) { first(d)["target"] = map[string]any{"path": "../AGENTS.md"} }, "not a clean workspace path"},
		"target outside a folder":  {func(d map[string]any) { first(d)["target"] = map[string]any{"path": "AGENTS.md"} }, "starts with the repository's folder"},
		"not instructions":         {func(d map[string]any) { first(d)["target"] = map[string]any{"path": "api/main.go"} }, "not a Markdown instruction file"},
		"inside git":               {func(d map[string]any) { first(d)["target"] = map[string]any{"path": "api/.git/AGENTS.md"} }, "inside .git"},
		"unknown scope":            {func(d map[string]any) { first(d)["scope"] = "team" }, "scope is repository or personal"},
		"personal with a file":     {func(d map[string]any) { first(d)["scope"] = "personal" }, "no target file"},
		"personal section":         {func(d map[string]any) { d["proposals"].([]any)[1].(map[string]any)["section"] = "hobbies" }, "section is style, verification or ask"},
		"no evidence":              {func(d map[string]any) { first(d)["evidence"] = []any{} }, "cite 1 to 8 pieces of evidence"},
		"evidence without quote": {func(d map[string]any) {
			first(d)["evidence"] = []any{map[string]any{"quote": "", "conversation": "c1"}}
		}, "quotes the work"},
		"evidence without source": {func(d map[string]any) { first(d)["evidence"] = []any{map[string]any{"quote": "x", "conversation": ""}} }, "names its conversation"},
		"new file with find": {func(d map[string]any) {
			first(d)["target"] = map[string]any{"path": "api/x/AGENTS.md", "new": true}
			first(d)["edit"] = map[string]any{"find": "a", "text": "b"}
		}, "a new file has no text to find"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d := lessonsStarter(t)
			c.change(d)
			raw, _ := json.Marshal(d)
			_, err := ParseLessons(string(raw))
			if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), c.reason) {
				t.Fatalf("want a refusal naming %q, got %v", c.reason, err)
			}
		})
	}
	if _, err := ParseLessons("Add a verification rule to AGENTS.md."); !errors.Is(err, ErrInvalid) {
		t.Fatal("prose accepted as lessons.v1:", err)
	}
}

// An agent publishes through the normal artifact path: a lessons.v1 report is
// JSON and every version validates; a broken one is refused with its reason.
func TestLessonsPublishAsAValidatedReport(t *testing.T) {
	s, _ := open(t, t.TempDir())
	placeholder := Lessons{Schema: LessonsSchema, Outcome: LessonsInProgress, Summary: "Under way."}
	review, err := s.PublishLessons("alpha", "archive-x", "Lessons · Alpha", placeholder, Source{Kind: "agent", SessionID: "s", TurnID: "started"})
	if err != nil || review.Format != "json" || review.Kind != "report" || review.Versions[0].Schema != LessonsSchema {
		t.Fatal(review, err)
	}
	body, _ := Template("lessons")
	agent := Author{Kind: "agent", SessionID: "s"}
	if _, err = s.Put("alpha", Put{ID: review.ID, Content: "## Proposals\n\nAdd a rule.", Author: agent}); !errors.Is(err, ErrInvalid) {
		t.Fatal("prose accepted into a lessons report:", err)
	}
	broken := strings.Replace(body, `"scope": "personal"`, `"scope": "team"`, 1)
	if _, err = s.Put("alpha", Put{ID: review.ID, Content: broken, Author: agent}); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "proposal table-driven-tests: scope is repository or personal") {
		t.Fatal(err)
	}
	doc, err := s.Put("alpha", Put{ID: review.ID, Content: body, Author: agent})
	if err != nil || doc.Latest() != 2 || doc.Versions[1].Schema != LessonsSchema {
		t.Fatal(doc, err)
	}
	// A new lessons file through `lazybox artifact put` is the same typed report.
	created, err := s.Put("alpha", Put{Title: "Lessons", Content: body, Author: agent})
	if err != nil || created.Kind != "report" || created.Format != "json" {
		t.Fatal(created, err)
	}
	if _, err = s.PublishLessons("alpha", "archive-y", "Lessons", Lessons{Schema: LessonsSchema, Outcome: LessonsProposed}, Source{Kind: "agent"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("an empty proposal list published as proposals:", err)
	}
}
