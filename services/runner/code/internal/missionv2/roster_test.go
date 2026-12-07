package missionv2

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func policyWith(t *testing.T, edit func(map[string]any)) string {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal([]byte(DefaultPolicy), &p); err != nil {
		t.Fatal(err)
	}
	edit(p)
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func roster(roles ...string) []map[string]string {
	var out []map[string]string
	for _, r := range roles {
		out = append(out, map[string]string{"role": r, "prompt": "Focus on " + r})
	}
	return out
}

func TestPolicyRosterValidation(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		consultants  any
	}{
		{"valid", "", roster("design", "security", "test")},
		{"duplicate", "unique", roster("design", "design")},
		{"not-an-identifier", "unique lowercase identifier", roster("Design Lead")},
		{"too-many", "at most 4", roster("a", "b", "c", "d", "e")},
		{"no-prompt", "needs a prompt", []map[string]string{{"role": "design", "prompt": " "}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, err := ParsePolicy(policyWith(t, func(p map[string]any) { p["consultants"] = tc.consultants }))
			if tc.reason == "" {
				if err != nil || len(m.Consultants) != 3 {
					t.Fatal(m.Consultants, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("got %v, want a refusal naming %q", err, tc.reason)
			}
		})
	}
}

// Seats of one round close independently; the round is open until every
// seat has closed, each review and response lands on its own seat, and an
// owner decision row names its role.
func TestRosterSeatsCloseIndependently(t *testing.T) {
	raw := policyWith(t, func(p map[string]any) { p["consultants"] = roster("design", "security") })
	_, pin, err := ParsePolicy(raw)
	if err != nil {
		t.Fatal(err)
	}
	s := State{Mission: Mission{PolicyPin: pin}, Proposed: &Pin{Digest: "v"}}
	seats := s.NewCouncil("plan", "v", s.Proposed, nil, 1, 1)
	if len(seats) != 2 || seats[0].Role != "design" || seats[1].Role != "security" || seats[0].Execution == seats[1].Execution || !seats[0].Deadline.Equal(seats[1].Deadline) {
		t.Fatalf("seats: %+v", seats)
	}
	var e Event
	e.SetCouncil(seats)
	if err := validRoster(e); err != nil {
		t.Fatal(err)
	}
	fold(&s, Event{Type: "council.started", Round: e.Round, Roster: e.Roster})
	design, security := seats[0].Execution, seats[1].Execution
	blocker := Finding{ID: "f1", Severity: "blocker", Class: "must-fix"}
	fold(&s, Event{Type: "council.reviewed", Actor: security, Review: &Review{Verdict: "request-changes", Findings: []Finding{blocker}}})
	if s.Seat(design).Closed || !s.Seat(security).Closed || !s.CouncilOpen() || s.CouncilState() != "open" || s.ActiveRole(design) != "consultant" || s.ActiveRole(security) != "" {
		t.Fatalf("one seat's review closed the round or the wrong seat: %+v", s.Council())
	}
	fold(&s, Event{Type: "council.closed", Finding: design, Note: "missing"})
	if s.CouncilOpen() || s.CouncilState() != "missing" || s.Seat(security).Outcome != "submitted" {
		t.Fatalf("round after every seat closed: %+v", s.Council())
	}
	rows := s.ApprovalExceptions()
	if !slices.Contains(rows, "design/missing-review") || !slices.Contains(rows, "security/f1") || slices.Contains(rows, "f1") || slices.Contains(rows, "missing-review") {
		t.Fatalf("decision rows must name their role: %v", rows)
	}
	fold(&s, Event{Type: "council.responded", Role: "security", Finding: "f1", Response: &Response{Decision: "accepted", Note: "fixed"}})
	if rows = s.ApprovalExceptions(); slices.Contains(rows, "security/f1") || s.Seat(design).Responses != nil {
		t.Fatalf("a response landed on the wrong seat: %v", rows)
	}
	fold(&s, Event{Type: "council.notified", Finding: design})
	if !s.Seat(design).Notified || !s.Seat(security).Notified {
		t.Fatal("the head is told of the round once, for every seat")
	}
	// A seat with a duplicate role or another round is refused.
	bad := seats[1].Copy()
	bad.Role = "design"
	if validRoster(Event{Round: &seats[0], Roster: []Round{bad}}) == nil {
		t.Fatal("duplicate role seat accepted")
	}
}

// Without a roster the policy seats the single unnamed consultant.
func TestPolicyWithoutRosterSeatsOneConsultant(t *testing.T) {
	_, pin, err := ParsePolicy(DefaultPolicy)
	if err != nil {
		t.Fatal(err)
	}
	s := State{Mission: Mission{PolicyPin: pin}}
	if seats := s.NewCouncil("plan", "v", &Pin{}, nil, 1, 1); len(seats) != 1 || seats[0].Role != "" {
		t.Fatalf("seats: %+v", seats)
	}
}

func TestListPoliciesReportsInvalidFilesAndResolvesByDigest(t *testing.T) {
	dir := t.TempDir()
	good := policyWith(t, func(p map[string]any) { p["id"], p["name"] = "strict", "Strict" })
	for name, content := range map[string]string{"strict.json": good, "bad.json": "{", ".hidden.json": good, "readme.md": "x"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "strict.json"), filepath.Join(dir, "link.json")); err != nil {
		t.Fatal(err)
	}
	all, err := ListPolicies(dir)
	if err != nil || len(all) != 3 || !all[0].Builtin || all[1].File != "bad.json" || all[1].Error == "" || all[2].Name != "Strict" {
		t.Fatalf("listing: %+v %v", all, err)
	}
	if content, err := ResolvePolicy(dir, all[2].Digest); err != nil || content != good {
		t.Fatal(content, err)
	}
	if content, err := ResolvePolicy(dir, ""); err != nil || content != DefaultPolicy {
		t.Fatal("an empty digest is the built-in policy", err)
	}
	if _, err := ResolvePolicy(dir, "unknown"); err == nil {
		t.Fatal("an unknown digest resolved")
	}
	if missing, err := ListPolicies(filepath.Join(dir, "absent")); err != nil || len(missing) != 1 {
		t.Fatal("a missing folder lists only the built-in policy", missing, err)
	}
}
