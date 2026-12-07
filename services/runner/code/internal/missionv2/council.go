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

// lastRound returns the latest round of a phase.
func (s State) lastRound(phase string) *Round {
	for i := len(s.Rounds) - 1; i >= 0; i-- {
		if s.Rounds[i].Phase == phase {
			r := s.Rounds[i].Copy()
			return &r
		}
	}
	return nil
}

// NextRound numbers the next automatic round of a phase within its cycle.
// ok is false once the cycle has had its two rounds: only the person opens
// another cycle. Delivery rounds start in the cycle of the approved plan.
func (s State) NextRound(phase string) (cycle, number uint32, ok bool) {
	cycle, number = 1, 1
	if last := s.lastRound(phase); last != nil {
		cycle, number = last.Cycle, last.Number+1
	} else if plan := s.lastRound("plan"); phase == "delivery" && plan != nil {
		cycle = plan.Cycle
	}
	return cycle, number, number <= 2
}

// NewCycle numbers the first round of a cycle the person opens.
func (s State) NewCycle(phase string) uint32 {
	if last := s.lastRound(phase); last != nil {
		return last.Cycle + 1
	}
	if plan := s.lastRound("plan"); plan != nil {
		return plan.Cycle
	}
	return 1
}

// ApprovalExceptions lists what the person must explicitly accept to approve
// the proposed plan: every must-fix or blocker raised in any round of the
// current plan cycle that the head did not accept, a missing or unresolved
// last review, and an unreviewed revision.
func (s State) ApprovalExceptions() []string {
	r := s.lastRound("plan")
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
	// The latest review in this cycle states what is still open: a consultant
	// that saw its earlier findings and did not raise them again closed them.
	// When the last round produced no review, the earlier one still stands.
	var reviewed *Round
	for i := range s.Rounds {
		if round := s.Rounds[i]; round.Phase == "plan" && round.Cycle == r.Cycle && round.Review != nil {
			reviewed = &s.Rounds[i]
		}
	}
	if reviewed != nil {
		for _, f := range reviewed.Review.Findings {
			response, answered := reviewed.Responses[f.ID]
			if (f.Severity == "blocker" || f.Class == "must-fix") && (!answered || response.Decision != "accepted") {
				rows = append(rows, f.ID)
			}
		}
		if reviewed.Review.Verdict == "request-changes" && len(rows) == 0 {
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
