package missionv2

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Round struct {
	Reports                             []ReportPin
	Plan                                Pin
	Members                             []Member
	Notified                            bool
	Cycle, Number                       uint32
	Phase, Digest, Execution, Workspace string
	Deadline                            time.Time
	Closed                              bool
	Outcome                             string
	Review                              *Review
	Responses                           map[string]Response
	Concern                             string
	Refused                             *Review
}
type Finding struct {
	ID, Severity, Class, Claim, Proposal string
	Citations                            []string
}
type Review struct {
	Verdict  string
	Findings []Finding
	Criteria map[string]string
}
type Response struct{ Decision, Note, Task string }

func (r Round) Copy() Round {
	b, _ := json.Marshal(r)
	var copy Round
	_ = json.Unmarshal(b, &copy)
	return copy
}

func (s State) CurrentRound() *Round {
	if len(s.Rounds) == 0 {
		return nil
	}
	r := s.Rounds[len(s.Rounds)-1].Copy()
	return &r
}

func (r Round) ValidateReview(review Review, resolve func(string) error) error {
	if !slices.Contains([]string{"approve", "approve-with-comments", "request-changes"}, review.Verdict) {
		return errors.New("invalid consultant verdict")
	}
	if len(review.Findings) > 128 {
		return errors.New("too many findings")
	}
	if review.Verdict == "request-changes" && len(review.Findings) == 0 {
		return errors.New("a request for changes needs a finding")
	}
	seen := map[string]bool{}
	for _, f := range review.Findings {
		if !planID.MatchString(f.ID) || seen[f.ID] || !slices.Contains([]string{"blocker", "major", "minor"}, f.Severity) || !slices.Contains([]string{"must-fix", "advisory"}, f.Class) || strings.TrimSpace(f.Claim) == "" || len(f.Citations) == 0 {
			return fmt.Errorf("incomplete or duplicate finding %q", f.ID)
		}
		seen[f.ID] = true
		for _, c := range f.Citations {
			if err := resolve(c); err != nil {
				return fmt.Errorf("finding %s citation %q: %w", f.ID, c, err)
			}
		}
	}
	if r.Phase == "delivery" {
		for id, disposition := range review.Criteria {
			if !planID.MatchString(id) || !slices.Contains([]string{"pass", "fail", "cannot-assess"}, disposition) {
				return fmt.Errorf("invalid delivery verdict for %s", id)
			}
		}
	}
	if r.Phase == "plan" && len(review.Criteria) > 0 {
		return errors.New("criterion verdicts belong to delivery review")
	}
	return nil
}

// ResolvePlanCitation resolves a restricted JSON path in the pinned bytes. Each
// segment names an object field or an array index, without evaluation.
func ResolvePlanCitation(pin Pin, citation string) error {
	prefix := "plan@" + pin.Digest + ":"
	p, ok := strings.CutPrefix(citation, prefix)
	if !ok || p == "" {
		return errors.New("citation must identify this plan revision")
	}
	p = strings.TrimPrefix(strings.TrimPrefix(p, "$"), ".")
	if p == "" {
		return errors.New("citation needs a plan field")
	}
	var value any
	if err := json.Unmarshal([]byte(pin.Content), &value); err != nil {
		return err
	}
	for _, part := range strings.Split(p, ".") {
		field, rest, hasIndex := strings.Cut(part, "[")
		obj, ok := value.(map[string]any)
		if !ok {
			return errors.New("expected an object in path")
		}
		value, ok = obj[field]
		if !ok {
			return fmt.Errorf("unknown plan field %q", field)
		}
		if hasIndex {
			index, ok := strings.CutSuffix(rest, "]")
			i, err := strconv.Atoi(index)
			list, listOK := value.([]any)
			if !ok || err != nil || !listOK || i < 0 || i >= len(list) {
				return errors.New("invalid array index")
			}
			value = list[i]
		}
	}
	return nil
}

func (s State) ApprovalExceptions() []string {
	r := s.CurrentRound()
	if r == nil {
		return nil
	}
	rows := []string{}
	if s.Proposed != nil && r.Digest != s.Proposed.Digest {
		rows = append(rows, "unreviewed-revision")
	}
	if r.Review == nil {
		rows = append(rows, "missing-review")
	}
	if r.Concern != "" {
		rows = append(rows, "unresolved-concern")
	}
	if r.Review != nil {
		for _, f := range r.Review.Findings {
			response, ok := r.Responses[f.ID]
			if f.Severity == "blocker" || f.Class == "must-fix" && (!ok || response.Decision != "accepted") {
				rows = append(rows, f.ID)
			}
		}
		if r.Review.Verdict == "request-changes" && len(rows) == 0 {
			rows = append(rows, "request-changes")
		}
	}
	return rows
}

func (s State) NewRound(phase, digest string, pin *Pin, members []Member, cycle, number uint32) Round {
	m, _ := s.ManifestPolicy()
	timeout, _ := time.ParseDuration(m.RoundTimeout)
	return Round{Plan: *pin, Members: slices.Clone(members), Phase: phase, Digest: digest, Cycle: cycle, Number: number, Execution: rand.Text(), Workspace: rand.Text(), Deadline: time.Now().UTC().Add(timeout)}
}
