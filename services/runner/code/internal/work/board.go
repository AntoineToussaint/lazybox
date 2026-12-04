package work

import (
	"slices"
	"strings"
)

const BoardPosted = "board.posted"
const BoardReceived = "board.received"

type BoardReceipt struct{ Message, Task, Attempt, Status string }

func (s *State) foldBoard(e Event) error {
	if e.Type == BoardPosted {
		p, ok := decode[MessagePayload](e)
		if !ok || (e.Actor.Kind != ActorHuman && e.Actor.Kind != ActorAgent) || strings.TrimSpace(p.Text) == "" || len(p.Text) > MaxMessage {
			return refuse("enter a board message of up to %d bytes", MaxMessage)
		}
		p.From, p.FromLabel = "", "You"
		if e.Actor.Kind == ActorAgent {
			label := s.BoardMember(e.Actor.Conversation)
			if label == "" {
				return refuse("only an active mission participant can post")
			}
			if s.SentSince(e.Actor.Conversation, "", e.At.Add(-MessageWindow)) >= MessagesPerWindow {
				return refuse("at most %d board posts per minute", MessagesPerWindow)
			}
			p.From, p.FromLabel = e.Actor.Conversation, label
		}
		if p.ReplyTo != "" {
			var parent *Message
			for _, m := range s.Messages {
				if m.Kind == "board" && m.Message == p.ReplyTo {
					parent = m
					break
				}
			}
			if parent == nil {
				return refuse("unknown board post")
			}
			if len(p.Tasks) == 0 {
				for _, id := range parent.Tasks {
					if t := s.Task(id); t != nil && !t.Canceled && t.ClosedAt.IsZero() {
						p.Tasks = append(p.Tasks, id)
					}
				}
				// A worker can start a board discussion without selecting its own task.
				// A reply should reach that worker while it still holds the assignment.
				for _, t := range s.Tasks {
					a := t.Current()
					if parent.From != "" && a != nil && !a.Ended && !t.Canceled && t.ClosedAt.IsZero() && a.Conversation == parent.From && !slices.Contains(p.Tasks, t.ID) {
						p.Tasks = append(p.Tasks, t.ID)
					}
				}
			}
		}
		var grants []string
		if p.Shared {
			for _, g := range s.Grants {
				if s.Live(g) && g.Holder != MissionHolder(s.ID) && g.Holder != p.From {
					grants = append(grants, g.Grant)
				}
			}
		}
		seen := map[string]bool{}
		for _, id := range p.Tasks {
			t := s.Task(id)
			if t == nil || t.Canceled || !t.ClosedAt.IsZero() || seen[id] {
				return refuse("invalid or closed recipient task %q", id)
			}
			seen[id] = true
		}
		p.Message = e.ID
		p.Kind = "board"
		s.Messages = append(s.Messages, &Message{BoardGrants: grants, MessagePayload: p, Seq: e.Seq, At: e.At, Receipts: map[string]string{}})
		return nil
	}
	p, ok := decode[BoardReceipt](e)
	if !ok || e.Actor.Kind != ActorLazybox {
		return refuse("invalid delivery receipt")
	}
	for _, m := range s.Messages {
		if m.Message == p.Message {
			for _, grant := range m.BoardGrants {
				if p.Task == "" && p.Attempt == GrantSubject(grant) {
					m.Receipts[p.Attempt] = p.Status
					return nil
				}
			}
			for _, id := range m.Tasks {
				if id == p.Task && s.Task(id).attempt(p.Attempt) != nil {
					m.Receipts[p.Attempt] = p.Status
					return nil
				}
			}
		}
	}
	return refuse("unknown board recipient")
}

func (s *State) PendingBoardAttempt(m *Message, id string) *Attempt {
	t := s.Task(id)
	a := t.Current()
	if s.Canceled || t.Canceled || !t.ClosedAt.IsZero() || a == nil || a.Ended || a.Conversation == "" || (a.Dispatch != nil && a.Started.IsZero()) || !boardPending(m.Receipts[a.ID]) {
		return nil
	}
	return a
}

// BoardMember resolves the actor from the current mission assignment or live grant.
func (s *State) BoardMember(conversation string) string {
	if s.Canceled || conversation == "" {
		return ""
	}
	if g := s.HeldBy(conversation); g != nil && conversation != MissionHolder(s.ID) {
		if g.Title != "" {
			return g.Title
		}
		return "Orchestrator"
	}
	for _, t := range s.Tasks {
		a := t.Current()
		if !t.Canceled && t.ClosedAt.IsZero() && a != nil && !a.Ended && a.Conversation == conversation && (a.Grant == "" || s.Live(s.Grant(a.Grant))) {
			return t.Title
		}
	}
	return ""
}

type BoardTarget struct{ Task, Attempt, Conversation string }

func (s *State) PendingBoardTargets(m *Message) []BoardTarget {
	var targets []BoardTarget
	for _, id := range m.Tasks {
		if a := s.PendingBoardAttempt(m, id); a != nil && a.Conversation != m.From {
			targets = append(targets, BoardTarget{id, a.ID, a.Conversation})
		}
	}
	for _, id := range m.BoardGrants {
		g := s.Grant(id)
		key := GrantSubject(id)
		if s.Live(g) && boardPending(m.Receipts[key]) {
			targets = append(targets, BoardTarget{"", key, g.Holder})
		}
	}
	return targets
}
func boardPending(status string) bool {
	return status == "" || status == "Queued" || strings.HasPrefix(status, "Retrying: ")
}
func (s *State) HasPendingBoardPost() bool {
	for _, m := range s.Messages {
		if len(s.PendingBoardTargets(m)) != 0 {
			return true
		}
	}
	return false
}
