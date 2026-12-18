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
	CandidateID                         string `json:",omitempty"`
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
	// Role names the policy roster seat this consultant holds; empty for the
	// single unnamed consultant. Every seat of a round shares its phase,
	// cycle, number, subject and deadline, and reviews blind.
	Role string `json:",omitempty"`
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

// Council returns the seats of the latest round: the trailing rounds that
// share its phase, cycle and number. A single-consultant round has one seat.
func (s State) Council() []Round {
	if len(s.Rounds) == 0 {
		return nil
	}
	last := s.Rounds[len(s.Rounds)-1]
	i := len(s.Rounds) - 1
	for i > 0 && sameRound(s.Rounds[i-1], last) {
		i--
	}
	out := make([]Round, 0, len(s.Rounds)-i)
	for _, r := range s.Rounds[i:] {
		out = append(out, r.Copy())
	}
	return out
}

func sameRound(a, b Round) bool {
	return a.Phase == b.Phase && a.Cycle == b.Cycle && a.Number == b.Number && a.Digest == b.Digest
}

// CouncilOpen reports that a seat of the latest round has not reported or
// closed: the round completes only when every seat has.
func (s State) CouncilOpen() bool {
	for _, r := range s.Council() {
		if !r.Closed {
			return true
		}
	}
	return false
}

// CouncilState summarizes the latest round: open while any seat is open,
// submitted when every seat submitted, otherwise the first other outcome.
func (s State) CouncilState() string {
	seats := s.Council()
	if len(seats) == 0 {
		return ""
	}
	state := "submitted"
	for _, r := range seats {
		if !r.Closed {
			return "open"
		}
		if r.Outcome != "submitted" && state == "submitted" {
			state = r.Outcome
		}
	}
	return state
}

// Seat returns the latest round's seat held by an execution, open or not.
func (s State) Seat(exec string) *Round {
	for _, r := range s.Council() {
		if r.Execution == exec {
			return &r
		}
	}
	return nil
}

// seatIndex finds the index in s.Rounds of the latest round's seat matching
// match, or the last round when none does (journals written before rosters
// hold one seat per round).
func (s *State) seatIndex(match func(Round) bool) int {
	last := len(s.Rounds) - 1
	for i := last; i >= 0 && sameRound(s.Rounds[i], s.Rounds[last]); i-- {
		if match(s.Rounds[i]) {
			return i
		}
	}
	return last
}

// closeOpenSeats closes every open seat of the latest round with an outcome.
func (s *State) closeOpenSeats(outcome string, notified bool) {
	if len(s.Rounds) == 0 {
		return
	}
	last := len(s.Rounds) - 1
	for i := last; i >= 0 && sameRound(s.Rounds[i], s.Rounds[last]); i-- {
		if !s.Rounds[i].Closed {
			s.Rounds[i].Closed = true
			s.Rounds[i].Outcome = outcome
			if notified {
				s.Rounds[i].Notified = true
			}
		}
	}
}

// appendCouncil adds the seats an event starts.
func (s *State) appendCouncil(e Event) {
	if e.Round != nil {
		add := func(r Round) {
			seat := r.Copy()
			if seat.Phase == "delivery" && s.Candidate != nil {
				seat.CandidateID = s.Candidate.ID
			}
			s.Rounds = append(s.Rounds, seat)
		}
		add(*e.Round)
		for _, r := range e.Roster {
			add(r)
		}
	}
}

// SetCouncil records the seats of a new round on the event that starts it.
func (e *Event) SetCouncil(seats []Round) {
	if len(seats) == 0 {
		return
	}
	e.Round = &seats[0]
	e.Roster = seats[1:]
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

// ApprovalExceptions lists decisions for the proposed plan or the current
// delivery, never both. A plan requires decisions on every must-fix or blocker raised in any round of the
// current plan cycle that the head did not accept, a missing or unresolved
// last review, and an unreviewed revision. Rows of a roster seat are
// prefixed with its role ("security/missing-review", "security/f1").
func (s State) ApprovalExceptions() []string {
	if s.Proposed == nil {
		return s.deliveryExceptions()
	}
	r := s.lastRound("plan")
	if r == nil {
		return nil
	}
	rows := []string{}
	if s.Proposed != nil && r.Digest != s.Proposed.Digest {
		rows = append(rows, "unreviewed-revision")
	}
	var seats []Round
	for _, round := range s.Rounds {
		if round.Phase == "plan" && sameRound(round, *r) {
			seats = append(seats, round)
		}
	}
	for _, seat := range seats {
		row := func(id string) string {
			if seat.Role == "" {
				return id
			}
			return seat.Role + "/" + id
		}
		if seat.Review == nil {
			rows = append(rows, row("missing-review"))
		}
		if seat.Concern != "" {
			rows = append(rows, row("unresolved-concern"))
		}
		// The latest review in this cycle states what is still open: a
		// consultant that saw its earlier findings and did not raise them
		// again closed them. When the last round produced no review, the
		// earlier one still stands. Each role answers for its own findings.
		var reviewed *Round
		for i := range s.Rounds {
			if round := s.Rounds[i]; round.Phase == "plan" && round.Cycle == r.Cycle && round.Role == seat.Role && round.Review != nil {
				reviewed = &s.Rounds[i]
			}
		}
		if reviewed != nil {
			open := 0
			for _, f := range reviewed.Review.Findings {
				response, answered := reviewed.Responses[f.ID]
				if (f.Severity == "blocker" || f.Class == "must-fix") && (!answered || response.Decision != "accepted") {
					rows = append(rows, row(f.ID))
					open++
				}
			}
			if reviewed.Review.Verdict == "request-changes" && open == 0 && (seat.Role != "" || len(rows) == 0) {
				rows = append(rows, row("request-changes"))
			}
		}
	}
	return rows
}

// NewCouncil returns the seats of a new round: one per role of the pinned
// policy's roster, or the single unnamed consultant when it names none.
func (s State) NewCouncil(phase, digest string, pin *Pin, members []Member, cycle, number uint32) []Round {
	first := s.NewRound(phase, digest, pin, members, cycle, number)
	m, _ := s.ManifestPolicy()
	if len(m.Consultants) == 0 {
		return []Round{first}
	}
	seats := make([]Round, 0, len(m.Consultants))
	for i, c := range m.Consultants {
		seat := first.Copy()
		if i > 0 {
			seat.Execution, seat.Workspace = rand.Text(), rand.Text()
		}
		seat.Role = c.Role
		seats = append(seats, seat)
	}
	return seats
}

// ConsultantPrompt is the focus the pinned policy gives a roster role.
func (s State) ConsultantPrompt(role string) string {
	m, _ := s.ManifestPolicy()
	for _, c := range m.Consultants {
		if c.Role == role {
			return c.Prompt
		}
	}
	return ""
}

func (s State) NewRound(phase, digest string, pin *Pin, members []Member, cycle, number uint32) Round {
	m, _ := s.ManifestPolicy()
	timeout, _ := time.ParseDuration(m.RoundTimeout)
	return Round{Plan: *pin, Members: slices.Clone(members), Phase: phase, Digest: digest, Cycle: cycle, Number: number, Execution: rand.Text(), Workspace: rand.Text(), Deadline: time.Now().UTC().Add(timeout)}
}

// A coordinator response cannot change the contents of an immutable
// candidate. Findings stand until a fresh review or an explicit owner
// decision. Required reviewer sign-offs are independently enforced.
func (s State) deliveryExceptions() []string {
	if !s.DeliveryReview || s.Candidate == nil || s.Candidate.Status != "ready" {
		return nil
	}
	var rows []string
	for _, seat := range s.Council() {
		if seat.Phase != "delivery" || seat.CandidateID != s.Candidate.ID || seat.Digest != s.Candidate.Digest || !seat.Closed {
			continue
		}
		prefix := "delivery/"
		if seat.Role != "" {
			prefix += seat.Role + "/"
		}
		if seat.Concern != "" {
			rows = append(rows, prefix+"unresolved-concern")
		}
		if seat.Review == nil {
			rows = append(rows, prefix+"missing-review")
			continue
		}
		start := len(rows)
		for _, f := range seat.Review.Findings {
			if f.Severity == "blocker" || f.Class == "must-fix" {
				rows = append(rows, prefix+"finding/"+f.ID)
			}
		}
		for id, result := range seat.Review.Criteria {
			if result != "pass" {
				rows = append(rows, prefix+"criterion/"+id+"/"+result)
			}
		}
		if seat.Review.Verdict == "request-changes" && len(rows) == start {
			rows = append(rows, prefix+"request-changes")
		}
	}
	slices.Sort(rows)
	return rows
}
