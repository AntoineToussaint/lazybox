package artifacts

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Checklist counts ordinary open rows only. GitHub rows depend on live
// evidence, so the chat resolves those separately, never from a checkbox.
type Checklist struct {
	ID                    string
	Version, Open, Manual uint32
}

var trackedStep = regexp.MustCompile("(?i)^(Merge|Checks pass on) [A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[0-9]+$")

func checklistCounts(content string) (open, manual uint32) {
	var list struct {
		Items []struct{ Text, Status string }
	}
	if json.Unmarshal([]byte(content), &list) != nil {
		return
	}
	for _, row := range list.Items {
		text := strings.TrimSpace(row.Text)
		if row.Status != "todo" || trackedStep.MatchString(text) {
			continue
		}
		open++
		if strings.HasPrefix(strings.ToLower(text), "you:") {
			manual++
		}
	}
	return
}

// ChecklistFor shares a workspace index across session reads. Build once per
// metadata change, without reading bodies or copying version histories.
func (s *Store) ChecklistFor(ws, session, conversation string) Checklist {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items[ws]) == 0 {
		return Checklist{}
	}
	if s.checklists == nil {
		s.checklists = make(map[string]map[string]*Artifact)
	}
	index := s.checklists[ws]
	if index == nil {
		index = make(map[string]*Artifact)
		for _, a := range s.items[ws] {
			if a.Retired != nil || a.Kind != "todo-list" || a.Title != "Definition of done" {
				continue
			}
			if a.OriginSessionID != "" {
				key := "s/" + a.OriginSessionID
				index[key] = newest(index[key], a)
			}
			if a.OriginConversationID != "" {
				key := "c/" + a.OriginConversationID
				index[key] = newest(index[key], a)
			}
		}
		s.checklists[ws] = index
	}
	a := newest(index["s/"+session], index["c/"+conversation])
	if a == nil {
		return Checklist{}
	}
	return Checklist{ID: a.ID, Version: a.Latest(), Open: a.openSteps, Manual: a.manualSteps}
}

func newest(a, b *Artifact) *Artifact {
	if a == nil || (b != nil && (b.UpdatedAt > a.UpdatedAt || b.UpdatedAt == a.UpdatedAt && b.ID < a.ID)) {
		return b
	}
	return a
}
