package work

import (
	"slices"
)

const (
	DeliveryAssessed = "delivery.assessed"
	VerdictRecorded  = "verdict.recorded"
	FindingFiled     = "finding.filed"
	FindingDisposed  = "finding.disposed"
)

// Assessment points to the delivery observation, review round or finding that owns the details.
type Assessment struct {
	Plan        string `json:"plan,omitempty"`
	Version     uint32 `json:"version,omitempty"`
	Task        string `json:"task"`
	Attempt     string `json:"attempt"`
	Ref         string `json:"ref"`
	Role        string `json:"role,omitempty"`
	Verdict     string `json:"verdict,omitempty"`
	Candidate   string `json:"candidate,omitempty"`
	Severity    string `json:"severity,omitempty"`
	Disposition string `json:"disposition,omitempty"`
	Round       int    `json:"round,omitempty"`
}

func (s *State) foldAssessment(e Event) error {
	p, ok := decode[Assessment](e)
	t := s.Task(p.Task)
	if !ok || e.Actor.Kind != ActorLazybox || t == nil || t.Current() == nil || t.Current().ID != p.Attempt || s.terminal(t) || e.Subject != TaskSubject(p.Task) || p.Ref == "" || !slices.Contains(e.Evidence, p.Ref) {
		return refuse("assessment needs a reference for a current task attempt")
	}
	if e.Type == DeliveryAssessed {
		t.Delivery = p
	}
	if e.Type == VerdictRecorded {
		t.Verdict = p
	}
	return nil
}

// Assess records an engine observation once on its attempt.
func (s *Store) Assess(id, kind, cause, key string, p Assessment) error {
	_, _, err := s.Append(id, Draft{Type: kind, Actor: Actor{Kind: ActorLazybox}, Subject: TaskSubject(p.Task), CausedBy: cause, Idempotency: key, Evidence: []string{p.Ref}, Payload: p})
	return err
}

func (t *Task) CheckingConversation() string {
	seen := map[string]bool{}
	for i := len(t.Evidence) - 1; i >= 0; i-- {
		r := t.Evidence[i]
		if r.Kind != EvidenceReview || t.Current() == nil || r.Attempt != t.Current().ID || seen[r.Ref] {
			continue
		}
		seen[r.Ref] = true
		if r.Outcome == OutcomePending {
			return r.Actor.Conversation
		}
	}
	return ""
}
