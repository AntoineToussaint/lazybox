package delivery

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// RequirementsSchema is a spec whose requirements are records, not lines of text.
const RequirementsSchema = "requirements.v1"

var requirementID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]*$")

// requirementSet is the requirements.v1 body of a spec artifact: each
// requirement is a record with an identity, a group, a level and the
// acceptance criteria that verify it, instead of a line of free text. Groups
// and requirements each nest to any depth through an optional parent, and the
// lists stay flat so an ID survives a move in the tree.
type requirementSet struct {
	Schema             string                 `json:"schema"`
	Problem            string                 `json:"problem"`
	Groups             []requirementGroup     `json:"groups"`
	Requirements       []requirement          `json:"requirements"`
	AcceptanceCriteria []requirementCriterion `json:"acceptanceCriteria"`
}

type requirementGroup struct {
	ID     string `json:"id"`
	Parent string `json:"parent,omitempty"`
	Title  string `json:"title"`
}

type requirement struct {
	ID         string   `json:"id"`
	Group      string   `json:"group"`
	Parent     string   `json:"parent,omitempty"`
	Level      string   `json:"level"`
	Statement  string   `json:"statement"`
	Rationale  string   `json:"rationale,omitempty"`
	VerifiedBy []string `json:"verifiedBy"`
}

type requirementCriterion struct {
	ID       string `json:"id"`
	Expected string `json:"expected"`
	Required *bool  `json:"required"`
}

// ParseRequirementsV1 validates a complete requirements.v1 document and
// returns its acceptance criteria, which bind like a spec.v2 revision's.
func ParseRequirementsV1(content string) ([]Criterion, error) {
	var set requirementSet
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&set); err != nil {
		return nil, fmt.Errorf("requirements.v1: %v", err)
	}
	if err := exactNames(content); err != nil {
		return nil, err
	}
	if strings.TrimSpace(set.Problem) == "" {
		return nil, fmt.Errorf("problem needs text")
	}
	if len(set.Groups) == 0 || len(set.Requirements) == 0 {
		return nil, fmt.Errorf("expected at least one group and one requirement")
	}
	if set.AcceptanceCriteria == nil {
		return nil, fmt.Errorf("acceptanceCriteria needs a list")
	}
	groups := map[string]bool{}
	groupParent := map[string]string{}
	for _, g := range set.Groups {
		if groups[g.ID] || !requirementID.MatchString(g.ID) || strings.TrimSpace(g.Title) == "" {
			return nil, fmt.Errorf("each group needs a unique ID and a title")
		}
		groups[g.ID] = true
		groupParent[g.ID] = g.Parent
	}
	if err := validateNesting("group", groupParent); err != nil {
		return nil, err
	}
	criteria := map[string]bool{}
	bound := []Criterion{}
	for _, c := range set.AcceptanceCriteria {
		if criteria[c.ID] || !criterionID.MatchString(c.ID) {
			return nil, fmt.Errorf("each acceptance criterion needs a unique ID of lowercase letters, digits, - and _")
		}
		if strings.TrimSpace(c.Expected) == "" || c.Required == nil {
			return nil, fmt.Errorf("criterion %s needs expected text and a required flag", c.ID)
		}
		criteria[c.ID] = true
		bound = append(bound, Criterion{c.ID, c.Expected, *c.Required})
	}
	seen := map[string]bool{}
	parent := map[string]string{}
	group := map[string]string{}
	for _, r := range set.Requirements {
		parent[r.ID], group[r.ID] = r.Parent, r.Group
	}
	if err := validateNesting("requirement", parent); err != nil {
		return nil, err
	}
	for _, r := range set.Requirements {
		if r.Parent != "" && group[r.Parent] != r.Group {
			return nil, fmt.Errorf("requirement %s must be in the same group as its parent %s", r.ID, r.Parent)
		}
		if seen[r.ID] || !requirementID.MatchString(r.ID) {
			return nil, fmt.Errorf("each requirement needs a unique ID")
		}
		seen[r.ID] = true
		if !groups[r.Group] {
			return nil, fmt.Errorf("requirement %s names unknown group %q", r.ID, r.Group)
		}
		switch r.Level {
		case "must", "should", "may":
		default:
			return nil, fmt.Errorf("requirement %s has unknown level %q (must, should or may)", r.ID, r.Level)
		}
		if strings.TrimSpace(r.Statement) == "" {
			return nil, fmt.Errorf("requirement %s needs a statement", r.ID)
		}
		if r.VerifiedBy == nil {
			return nil, fmt.Errorf("requirement %s needs a verifiedBy list (empty when nothing verifies it yet)", r.ID)
		}
		for _, id := range r.VerifiedBy {
			if !criteria[id] {
				return nil, fmt.Errorf("requirement %s is verified by unknown criterion %q", r.ID, id)
			}
		}
	}
	return bound, nil
}

// validateNesting checks a flat list that nests by parent ID: every parent
// names an entry of the list, and no entry is its own ancestor.
func validateNesting(what string, parent map[string]string) error {
	for id := range parent {
		at := id
		for steps := 0; parent[at] != ""; steps++ {
			next := parent[at]
			if _, ok := parent[next]; !ok {
				return fmt.Errorf("%s %s names unknown parent %q", what, at, next)
			}
			if steps >= len(parent) {
				return fmt.Errorf("%s %s is its own ancestor", what, id)
			}
			at = next
		}
	}
	return nil
}

// exactNames rejects a property whose name differs from the schema's only by
// case. encoding/json matches struct fields case-insensitively, so
// "VerifiedBy" would decode here, while a reader that parses the stored
// document finds no verifiedBy.
func exactNames(content string) error {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		return fmt.Errorf("requirements.v1: %v", err)
	}
	check := func(where string, fields map[string]json.RawMessage, names ...string) error {
		for name := range fields {
			known := false
			for _, n := range names {
				known = known || n == name
			}
			if !known {
				return fmt.Errorf("requirements.v1: unknown field %q in %s (names are case-sensitive)", name, where)
			}
		}
		return nil
	}
	if err := check("the document", doc, "schema", "problem", "groups", "requirements", "acceptanceCriteria"); err != nil {
		return err
	}
	for list, names := range map[string][]string{
		"groups":             {"id", "parent", "title"},
		"requirements":       {"id", "group", "parent", "level", "statement", "rationale", "verifiedBy"},
		"acceptanceCriteria": {"id", "expected", "required"},
	} {
		var rows []map[string]json.RawMessage
		if err := json.Unmarshal(doc[list], &rows); err != nil {
			return fmt.Errorf("requirements.v1: %s: %v", list, err)
		}
		for _, row := range rows {
			if err := check(list, row, names...); err != nil {
				return err
			}
		}
	}
	return nil
}
