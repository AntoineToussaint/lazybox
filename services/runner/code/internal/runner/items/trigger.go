package items

import (
	"errors"
	"slices"
)

// Trigger is the last grant for one action on a delivered PR. Replacing it
// requires seeing its ID, so retrying an old request cannot grant it twice.
type Trigger struct {
	// Only the current process can distinguish dispatch in progress from a
	// crash during dispatch. On restart the persisted status is unconfirmed.
	Sending                                bool `json:"-"`
	ID, Action, Head, Base, Branch, Method string
	Session, Conversation, Status          string
	Active                                 bool
}

func (l Link) Watching() bool {
	return slices.ContainsFunc(l.Triggers, func(t Trigger) bool { return t.Active })
}

// ChangeTrigger serializes registration, cancellation and reservation with
// item updates and unlinking. No network calls inside change.
func (s *Store) ChangeTrigger(workspace string, ref Ref, action string, change func(LinkView, Trigger) (Trigger, error)) error {
	var problem = errors.New("the pull request is no longer linked")
	err := s.update(func(st *state) bool {
		for i, l := range st.Links {
			if l.Workspace != workspace || l.Ref != ref || l.Deleted || l.Role != RoleDelivers {
				continue
			}
			at := slices.IndexFunc(l.Triggers, func(t Trigger) bool { return t.Action == action })
			var old Trigger
			if at >= 0 {
				old = l.Triggers[at]
			}
			next, err := change(LinkView{Link: l, Item: st.Items[ref.ID()]}, old)
			problem = err
			if err != nil || old == next {
				return false
			}
			if next.ID == "" {
				next.ID = newEventID()
			}
			next.Action = action
			rows := slices.Clone(l.Triggers)
			if at < 0 {
				rows = append(rows, next)
			} else {
				rows[at] = next
			}
			st.Links[i].Triggers = rows
			return true
		}
		return false
	})
	if err != nil {
		return err
	}
	return problem
}

// Empty status waits. A nonempty status consumes this grant. Only an
// explicit dispatch result may enqueue a turn or perform a write.
func TriggerDecision(t Trigger, item Item) (status string, dispatch bool) {
	p := item.PR
	if p == nil {
		return "", false
	}
	if t.Head != p.HeadSHA || t.Base != p.Base || t.Branch != p.Head {
		return "Stopped · PR revision or target changed", false
	}
	if item.RawState == "merged" {
		return "Merged", false
	}
	if item.RawState != "open" {
		return "Stopped · PR closed", false
	}
	switch t.Action {
	case "checks":
		switch p.Checks {
		case "success":
			return "Checks passed", false
		case "failure":
			return "Checks failed", false
		}
	case "fix":
		if p.Checks == "failure" {
			return "CI repair requested", true
		}
		if p.Checks == "success" {
			return "Checks passed · no repair needed", false
		}
	case "review":
		return "Review follow-up requested", true
	case "merge":
		if !p.Draft && p.Checks == "success" && p.Mergeable && p.MergeableState == "clean" && (p.Review == "" || p.Review == "approved") {
			return "Merged", true
		}
	}
	return "", false
}

// Settle passive outcomes in the same write as the observation, including
// observations from PR cards and from another trigger's successful merge.
func (st *state) settleTriggers(item Item) {
	for i, link := range st.Links {
		if link.Ref != item.Ref || link.Deleted || !link.Watching() {
			continue
		}
		var changed []Trigger
		for j, t := range link.Triggers {
			if !t.Active {
				continue
			}
			status, dispatch := TriggerDecision(t, item)
			if status == "" || dispatch {
				continue
			}
			if changed == nil {
				changed = slices.Clone(link.Triggers)
			}
			t.Active = false
			t.Status = status
			changed[j] = t
		}
		if changed != nil {
			st.Links[i].Triggers = changed
		}
	}
}
