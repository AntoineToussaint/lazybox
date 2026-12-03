package work

import "strings"

const (
	PullPublished  = "pr.published"
	CheckCompleted = "check.completed"
	CheckFailed    = "check.failed"
	CheckPending   = "check.pending"
)

// Publication pins the branch and exact head for which the driver requested CI.
type Publication struct {
	Branch       string `json:"branch"`
	Task         string `json:"task"`
	Attempt      string `json:"attempt"`
	Repository   string `json:"repository"`
	Number       int64  `json:"number"`
	Head         string `json:"head"`
	Workspace    string `json:"workspace"`
	Member       string `json:"member"`
	Ref          string `json:"ref"`
	ObservedHead string `json:"observed_head,omitempty"`
	Outcome      string `json:"outcome,omitempty"`
	Detail       string `json:"detail,omitempty"`
}

func (s *State) AllReviewed() bool {
	found := false
	for _, p := range s.Plans {
		if p.State != PlanStateApproved {
			continue
		}
		found = true
		for _, id := range p.Created {
			t := s.LatestRepair(id)
			if t == nil || t.Current() == nil || t.Delivery.Verdict != "delivered" || t.Verdict.Role != "reviewer" || t.Verdict.Verdict != OutcomePass || t.Verdict.Attempt != t.Current().ID {
				return false
			}
		}
	}
	return found
}

func (s *State) CanAccept(task string) bool {
	p := s.Publication
	return p.Task == task && p.Head != "" && p.Head == p.ObservedHead && p.Outcome == OutcomePass && s.LatestRepair(task) == s.Task(task)
}

func (s *State) LatestRepair(task string) *Task {
	root := s.retryRoot(task)
	for i := len(s.Tasks) - 1; i >= 0; i-- {
		t := s.Tasks[i]
		if t.ID == root || t.RetryRoot == root {
			return t
		}
	}
	return nil
}

func (s *State) foldPublication(e Event) error {
	p, ok := decode[Publication](e)
	t := s.Task(p.Task)
	if !ok || t == nil || t.Current() == nil || t.Current().ID != p.Attempt || e.Subject != TaskSubject(p.Task) || p.Head == "" || p.Number <= 0 || p.Ref == "" {
		return refuse("invalid mission pull request")
	}
	if e.Type == PullPublished {
		if e.Actor.Kind != ActorRule {
			return refuse("only a mission rule publishes a candidate")
		}
	} else {
		prev := s.Publication
		if e.Actor.Kind != ActorCheck || prev.Task != p.Task || prev.Head != p.Head || prev.Repository != p.Repository || prev.Number != p.Number || prev.Workspace != p.Workspace {
			return refuse("check belongs to a different publication")
		}
	}
	s.Publication = p
	return nil
}

// ObservePullRequest records provider changes even when no mission board is open.
func (st *Store) ObservePullRequest(workspace string, ev Evidence) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	for id, m := range st.missions {
		if m.err != nil || m.state.Canceled {
			continue
		}
		p := m.state.Publication
		if p.Workspace != workspace || p.Number != ev.Number || !strings.EqualFold(p.Repository, ev.Repository) {
			continue
		}
		t := m.state.Task(p.Task)
		if t == nil || m.state.Done(t) || m.state.LatestRepair(t.ID) != t {
			continue
		}
		outcome := ev.Outcome
		if ev.Head != p.Head || ev.State != "open" {
			outcome = OutcomeUnknown
		}
		if p.Outcome == outcome && p.ObservedHead == ev.Head && p.Detail == ev.Detail {
			continue
		}
		p.Outcome, p.ObservedHead, p.Detail = outcome, ev.Head, ev.Detail
		kind := CheckPending
		switch outcome {
		case OutcomePass:
			kind = CheckCompleted
		case OutcomeFail:
			kind = CheckFailed
		}
		var cause string
		for i := len(m.state.Events) - 1; i >= 0; i-- {
			e := m.state.Events[i]
			if e.Type == PullPublished {
				cause = e.ID
				break
			}
		}
		_, err := st.appendLocked(m, id, []Draft{{Type: kind, Subject: TaskSubject(t.ID), Actor: Actor{Kind: ActorCheck}, CausedBy: cause, Evidence: []string{ev.Ref}, Payload: p}})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *State) ReadyAfterReview(t *Task) bool {
	for _, id := range t.BlockedBy {
		before := s.LatestRepair(id)
		if before == nil || s.IntegrationReview(before) == nil {
			return false
		}
	}
	return true
}
