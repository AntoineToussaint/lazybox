package missionv2

import (
	"encoding/json"
	"slices"
	"testing"
)

// Scope edits can change which report constitutes delivery without changing
// any field of that task. Intermediate reports need not cite every source.
func TestAuditRevisionRequiresNewTerminalEvidence(t *testing.T) {
	p := planFixture(t)
	p.Tasks[0].Kind = "research"
	p.Tasks[0].Members = []string{}
	p.Tasks[0].DoneWhen = []Criterion{{ID: "research", Text: "Read", Signoff: "person"}}
	p.DoneWhen[0].Check = &Check{Member: "reports", Inputs: []string{"@recipe"}, Argv: []string{"test", "-s", "delivery.txt"}, Timeout: "1m"}
	part := p.Tasks[0]
	p.Tasks = append(p.Tasks, Task{ID: "final", Kind: "research", Title: "Review", Brief: "Cite every source", Members: []string{}, DependsOn: []string{part.ID}, DoneWhen: []Criterion{{ID: "final-proof", Text: "Review", Signoff: "person"}}})
	pin := func() *Pin {
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := ParsePlan(string(b))
		if err != nil {
			t.Fatal(err)
		}
		if err = parsed.ActivateDelivery(nil, false, "report"); err != nil {
			t.Fatal(err)
		}
		return &Pin{Content: string(b), Digest: Digest(string(b))}
	}
	st := State{Mission: Mission{Creation: Creation{Deliverable: "report"}, AuditSources: []Member{{Key: "api"}}}, Approved: pin()}
	st.Attempts = []Attempt{{Task: part.ID, Plan: st.Approved.Digest, Status: "done", Report: &ReportPin{Task: part.ID}}}
	p.Tasks = p.Tasks[:1]
	st.Proposed = pin()
	if !st.RevisionImpact(st.Proposed)[part.ID] {
		t.Error("promotion of an intermediate report preserves incomplete evidence")
	}
	fold(&st, Event{Type: "plan.approved"})
	if _, err := st.NewCandidate(); err == nil {
		t.Error("accepted partial report as final delivery")
	}
}

func TestPlanRevisionCannotAdoptSyntheticRepair(t *testing.T) {
	p := planFixture(t)
	before, _ := json.Marshal(p)
	st := State{Approved: &Pin{Content: string(before), Digest: "old"}, Repairs: []Repair{{ID: "repair-one"}}}
	st.Attempts = []Attempt{{Task: "repair-one", Plan: "old", Status: "done"}}
	p.Tasks[0].ID = "repair-one"
	after, _ := json.Marshal(p)
	st.Proposed = &Pin{Content: string(after), Digest: "new"}
	fold(&st, Event{Type: "plan.approved"})
	if _, err := st.NewCandidate(); err == nil {
		t.Fatal("new task inherited unrelated repair output")
	}
}

func TestDeliveryExceptionsMatchCurrentReview(t *testing.T) {
	st := State{Mission: Mission{Creation: Creation{DeliveryReview: true}}, Approved: &Pin{Digest: "p"}, Candidate: &Candidate{ID: "candidate", Digest: "c", Status: "ready"},
		Rounds: []Round{
			{Phase: "plan", Digest: "p", Closed: true, Review: &Review{Verdict: "approve"}},
			{Phase: "delivery", CandidateID: "candidate", Plan: Pin{Digest: "p"}, Digest: "c", Role: "design", Closed: true},
			{Phase: "delivery", CandidateID: "candidate", Plan: Pin{Digest: "p"}, Digest: "c", Role: "security", Closed: true, Review: &Review{Verdict: "request-changes", Findings: []Finding{{ID: "auth", Severity: "blocker"}}, Criteria: map[string]string{"check": "fail"}}},
		}}
	rows := st.ApprovalExceptions()
	for _, want := range []string{"delivery/design/missing-review", "delivery/security/finding/auth", "delivery/security/criterion/check/fail"} {
		if !slices.Contains(rows, want) {
			t.Errorf("missing %s in %v", want, rows)
		}
	}
	st.Rounds = append(st.Rounds, Round{Phase: "delivery", CandidateID: "candidate", Digest: "c", Cycle: 2, Closed: true, Review: &Review{Verdict: "approve"}})
	if rows := st.ApprovalExceptions(); len(rows) != 0 {
		t.Fatal("reused old review", rows)
	}
}
