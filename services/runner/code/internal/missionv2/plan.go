// Package missionv2 owns the plan and execution rules for the redesigned Missions.
package missionv2

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

const PlanSchema = "mission-plan.v1"

// DeliveryGate binds a published member to its merged revision. Release and
// deployment checks, when requested, must identify that same commit.
type DeliveryGate struct {
	Member      string `json:"member"`
	ReleaseTag  string `json:"releaseTag,omitempty"`
	Environment string `json:"environment,omitempty"`
}

type Plan struct {
	RequireMerged []DeliveryGate             `json:"requireMerged,omitempty"`
	Schema        string                     `json:"schema"`
	Summary       string                     `json:"summary"`
	DoneWhen      []Criterion                `json:"doneWhen"`
	Tasks         []Task                     `json:"tasks"`
	Policy        map[string]json.RawMessage `json:"x-default,omitempty"`
}

type Task struct {
	Milestone string      `json:"milestone,omitempty"`
	ID        string      `json:"id"`
	Title     string      `json:"title"`
	Brief     string      `json:"brief"`
	Kind      string      `json:"kind"`
	Members   []string    `json:"members"`
	DependsOn []string    `json:"dependsOn"`
	DoneWhen  []Criterion `json:"doneWhen"`
}

type Criterion struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Check   *Check `json:"check,omitempty"`
	Signoff string `json:"signoff,omitempty"`
}

type Check struct {
	Member  string   `json:"member"`
	Argv    []string `json:"argv"`
	Timeout string   `json:"timeout"`
	Inputs  []string `json:"inputs"`
}

var memberKey = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

func ValidMemberKey(id string) bool { return memberKey.MatchString(id) }

var planID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

func validateDeliveryGates(gates []DeliveryGate) error {
	seen := map[string]bool{}
	for _, gate := range gates {
		if !ValidMemberKey(gate.Member) || seen[gate.Member] {
			return errors.New("requireMerged needs unique member names")
		}
		seen[gate.Member] = true
		if gate.ReleaseTag != "" && (!memberKey.MatchString(gate.ReleaseTag) || strings.Contains(gate.ReleaseTag, "..") || strings.HasSuffix(gate.ReleaseTag, ".")) {
			return errors.New("releaseTag needs a simple tag such as v1.2.3")
		}
		if strings.TrimSpace(gate.Environment) != gate.Environment || len(gate.Environment) > 255 || strings.ContainsAny(gate.Environment, "\r\n") {
			return errors.New("invalid deployment environment")
		}
	}
	return nil
}

// ParsePlan validates a portable artifact, independently of the mission that may attach it.
func ParsePlan(content string) (*Plan, error) {
	if len(content) > 1<<20 || !json.Valid([]byte(content)) {
		return nil, errors.New("mission plan must be valid JSON of at most 1 MiB")
	}
	var p Plan
	dec := json.NewDecoder(strings.NewReader(content))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, err
	}
	if p.Schema != PlanSchema || strings.TrimSpace(p.Summary) == "" || len(p.Tasks) == 0 || len(p.Tasks) > 256 {
		return nil, errors.New("mission-plan.v1 needs a summary and 1 to 256 tasks")
	}
	if err := validateDeliveryGates(p.RequireMerged); err != nil {
		return nil, err
	}
	criteria := map[string]bool{}
	if err := validateCriteria(p.DoneWhen, criteria); err != nil {
		return nil, fmt.Errorf("mission: %w", err)
	}
	graph := map[string][]string{}
	for _, t := range p.Tasks {
		if len(t.Milestone) > 128 || strings.TrimSpace(t.Milestone) != t.Milestone {
			return nil, fmt.Errorf("task %s needs a trimmed milestone of at most 128 bytes", t.ID)
		}
		if !planID.MatchString(t.ID) || strings.TrimSpace(t.Title) == "" || strings.TrimSpace(t.Brief) == "" || t.DependsOn == nil || t.Members == nil {
			return nil, fmt.Errorf("task %q needs an ID, title, brief, members and dependencies", t.ID)
		}
		if _, exists := graph[t.ID]; exists {
			return nil, fmt.Errorf("duplicate task %q", t.ID)
		}
		if t.Kind != "code" && t.Kind != "research" || (t.Kind == "code") != (len(t.Members) > 0) {
			return nil, fmt.Errorf("task %s must be code with members or research without members", t.ID)
		}
		if err := validKeys(t.Members, memberKey); err != nil {
			return nil, fmt.Errorf("task %s members: %w", t.ID, err)
		}
		if err := validKeys(t.DependsOn, planID); err != nil {
			return nil, fmt.Errorf("task %s dependencies: %w", t.ID, err)
		}
		if err := validateCriteria(t.DoneWhen, criteria); err != nil {
			return nil, fmt.Errorf("task %s: %w", t.ID, err)
		}
		graph[t.ID] = t.DependsOn
	}
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return fmt.Errorf("dependency cycle at %s", id)
		}
		if done[id] {
			return nil
		}
		deps, exists := graph[id]
		if !exists {
			return fmt.Errorf("unknown dependency %s", id)
		}
		visiting[id] = true
		for _, dep := range deps {
			if err := visit(dep); err != nil {
				return err
			}
		}
		delete(visiting, id)
		done[id] = true
		return nil
	}
	for _, t := range p.Tasks {
		if err := visit(t.ID); err != nil {
			return nil, err
		}
	}
	return &p, nil
}

func validKeys(keys []string, grammar *regexp.Regexp) error {
	seen := map[string]bool{}
	for _, k := range keys {
		if !grammar.MatchString(k) || seen[k] {
			return fmt.Errorf("invalid or duplicate key %q", k)
		}
		seen[k] = true
	}
	return nil
}

func validateCriteria(rows []Criterion, seen map[string]bool) error {
	if len(rows) == 0 || len(rows) > 256 {
		return errors.New("expected 1 to 256 criteria")
	}
	for _, r := range rows {
		if !planID.MatchString(r.ID) || seen[r.ID] || strings.TrimSpace(r.Text) == "" {
			return fmt.Errorf("invalid or duplicate criterion %q", r.ID)
		}
		seen[r.ID] = true
		if !slices.Contains([]string{"", "coordinator", "person", "reviewer"}, r.Signoff) || r.Check == nil && r.Signoff == "" {
			return fmt.Errorf("criterion %s needs an approved check or a named sign-off", r.ID)
		}
		if r.Check == nil {
			continue
		}
		c := r.Check
		timeout, err := time.ParseDuration(c.Timeout)
		if !memberKey.MatchString(c.Member) || len(c.Argv) == 0 || strings.TrimSpace(c.Argv[0]) == "" || err != nil || timeout <= 0 || len(c.Inputs) == 0 {
			return fmt.Errorf("criterion %s needs a member, command, positive timeout and verifier inputs", r.ID)
		}
		for _, arg := range c.Argv {
			if strings.ContainsRune(arg, 0) {
				return fmt.Errorf("criterion %s has invalid argv", r.ID)
			}
		}
		for _, input := range c.Inputs {
			if _, err := path.Match(input, ""); err != nil || !fs.ValidPath(input) || input == "." || strings.ContainsAny(input, "\\\x00") {
				return fmt.Errorf("criterion %s has invalid verifier input %q", r.ID, input)
			}
		}
	}
	return nil
}

func (p *Plan) finalReport(id string) bool {
	return !slices.ContainsFunc(p.Tasks, func(t Task) bool { return slices.Contains(t.DependsOn, id) })
}

// Activate checks a parsed plan against the owner's selected workspace members and review setting.
func (p *Plan) Activate(members []string, deliveryReview bool) error {
	return p.ActivateDelivery(members, deliveryReview, "local")
}
func (p *Plan) ActivateDelivery(members []string, deliveryReview bool, deliverable string) error {
	for _, gate := range p.RequireMerged {
		if deliverable != "pull-requests" || !slices.Contains(members, gate.Member) {
			return fmt.Errorf("requireMerged needs pull request delivery and selected member %s", gate.Member)
		}
	}
	reportOnly := deliverable == "report"
	if reportOnly && len(members) != 0 {
		return errors.New("report-only missions have no repositories")
	}

	for _, c := range p.DoneWhen {
		if c.Check == nil || (c.Signoff != "person" && c.Signoff != "reviewer") || c.Signoff == "reviewer" && !deliveryReview {
			return fmt.Errorf("mission criterion %s requires an eligible independent sign-off", c.ID)
		}
		if c.Check != nil && !slices.Contains(members, c.Check.Member) && !(reportOnly && c.Check.ReportRecipe()) {
			return fmt.Errorf("criterion %s checks an unselected member", c.ID)
		}
	}
	if reportOnly {
		prereq := map[string]bool{}
		for _, task := range p.Tasks {
			for _, dep := range task.DependsOn {
				prereq[dep] = true
			}
		}
		if len(p.Tasks)-len(prereq) != 1 {
			return errors.New("select a single final task to supply the delivery report")
		}
	}
	graph := map[string][]string{}
	for _, t := range p.Tasks {
		graph[t.ID] = t.DependsOn
	}
	ancestors := map[string]map[string]bool{}
	var before func(string) map[string]bool
	before = func(id string) map[string]bool {
		if known, ok := ancestors[id]; ok {
			return known
		}
		out := map[string]bool{}
		for _, dep := range graph[id] {
			out[dep] = true
			for prev := range before(dep) {
				out[prev] = true
			}
		}
		ancestors[id] = out
		return out
	}
	writers := map[string][]string{}
	for _, t := range p.Tasks {
		if (t.Kind == "research") != reportOnly {
			return fmt.Errorf("pilot requires code tasks: %s", t.ID)
		}
		for _, m := range t.Members {
			if !slices.Contains(members, m) {
				return fmt.Errorf("task %s has unselected member %s", t.ID, m)
			}
			for _, prev := range writers[m] {
				if !before(t.ID)[prev] && !before(prev)[t.ID] {
					return fmt.Errorf("writers %s and %s of member %s need a dependency order", prev, t.ID, m)
				}
			}
			writers[m] = append(writers[m], t.ID)
		}
		for _, c := range t.DoneWhen {
			if c.Signoff == "reviewer" {
				return fmt.Errorf("reviewer sign-off is available only at mission delivery: %s", c.ID)
			}
			if c.Check != nil && !slices.Contains(t.Members, c.Check.Member) && !(reportOnly && c.Check.ReportRecipe()) {
				return fmt.Errorf("criterion %s checks a member outside task %s", c.ID, t.ID)
			}
		}
	}
	return nil
}
