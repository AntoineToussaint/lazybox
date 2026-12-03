package work

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/process"
)

func (a Action) pinnedRule(p *process.Process) (process.Rule, bool) {
	if p == nil {
		return process.Rule{}, false
	}
	if a.TriggerRole == "" {
		if a.Rule < 0 || a.Rule >= len(p.Rules) {
			return process.Rule{}, false
		}
		return p.Rules[a.Rule], true
	}
	role, ok := p.Roles.Get(a.TriggerRole)
	if !ok || a.TriggerIndex < 0 || a.TriggerIndex >= len(role.Triggers) {
		return process.Rule{}, false
	}
	trigger := role.Triggers[a.TriggerIndex]
	if !slices.Contains(trigger.On, a.Source) || (a.Source != process.Timer && a.Source != process.Stall) {
		return process.Rule{}, false
	}
	do := process.Action{Wake: a.TriggerRole}
	if trigger.Mode == "manual" {
		do = process.Action{Escalate: fmt.Sprintf("%s needs attention (%s)", a.TriggerRole, a.Source)}
	}
	return process.Rule{On: trigger.On, If: trigger.If, Do: do}, true
}

func budgetCancellation(crossing Event) Draft {
	return Draft{Type: MissionCanceled, Subject: MissionSubject, Actor: Actor{Kind: ActorLazybox}, CausedBy: crossing.ID, Payload: CancelPayload{Reason: "Mission budget exhausted"}}
}

// Scheduled returns outstanding clock-driven intents. A late timer coalesces
// missed intervals. A stalled attempt fires once per observed progress event.
func (s *State) Scheduled(now time.Time) []Draft {
	p := s.Process.Snapshot
	if p == nil || s.Canceled || s.Accepted || (s.Process.ApprovalRequired && !s.ProcessAllowed) || len(s.Events) == 0 {
		return nil
	}
	// Older Runners journaled exhaustion without applying the pinned stop
	// policy. Recover that crossing even if the mission is at a human gate.
	if g := s.HeldBy(MissionHolder(s.ID)); s.BudgetResponse(g) == "stop" {
		if crossing := s.lastBudgetEvent(g.Grant); crossing.Type == BudgetExhausted {
			return []Draft{budgetCancellation(crossing)}
		}
	}
	if s.MissionGate != "" {
		return nil
	}
	var drafts []Draft
	for _, name := range p.Roles.Keys {
		role, _ := p.Roles.Get(name)
		for index, trigger := range role.Triggers {
			emit := func(source, task string, cause Event, slot int64) {
				occurrence := fmt.Sprintf("%s/%s/%d/%s/%s/%d", s.ID, name, index, source, cause.ID, slot)
				a := Action{Rule: -1, TriggerRole: name, TriggerIndex: index, Source: source, Task: task, Key: fmt.Sprintf("trigger/%x", sha256.Sum256([]byte(occurrence)))}
				if _, exists := s.Event(a.Key); exists {
					return
				}
				r, ok := a.pinnedRule(p)
				if !ok {
					return
				}
				a.Do = r.Do
				kind := RuleIntent
				subject := MissionSubject
				if task != "" {
					subject = TaskSubject(task)
				}
				if r.If != "" {
					cond, err := process.CompileCondition(r.If, source)
					if err == nil {
						var pass bool
						pass, err = cond.Eval(context.Background(), ruleVariables(s, Event{ID: a.Key, Subject: subject, Type: source}))
						if err == nil && !pass {
							return
						}
					}
					if err != nil {
						kind = RuleFailed
						a.Error = err.Error()
					}
				}
				drafts = append(drafts, Draft{Type: kind, Subject: subject, Actor: Actor{Kind: ActorRule, Role: s.Process.Preset}, CausedBy: cause.ID, Idempotency: a.Key, Payload: a})
			}
			if period := time.Duration(trigger.Every); period > 0 && now.Sub(s.Created) >= period {
				emit(process.Timer, "", s.Events[0], int64(now.Sub(s.Created)/period))
			}
			if after := time.Duration(trigger.After); after > 0 {
				for _, t := range s.Tasks {
					at := t.Current()
					if at == nil || at.Role != name || at.Ended || s.terminal(t) {
						continue
					}
					if _, open := t.OpenGate(); open {
						continue
					}
					if now.Sub(t.Updated) < after {
						continue
					}
					for i := len(s.Events) - 1; i >= 0; i-- {
						e := s.Events[i]
						if e.Subject != TaskSubject(t.ID) || e.Type == RuleIntent || e.Type == RuleCompleted || e.Type == RuleFailed || e.Type == EscalationRaised || e.Type == NotificationRequested {
							continue
						}
						if now.Sub(e.At) >= after {
							emit(process.Stall, t.ID, e, 0)
						}
						break
					}
				}
			}
		}
	}
	return drafts
}

// Schedule rechecks deadlines under the mission journal lock, so a concurrent
// task report cannot race an obsolete stall into the log.
func (s *Store) Schedule(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.missions[id]
	if m == nil {
		return ErrNotFound
	}
	if m.err != nil {
		return m.err
	}
	drafts := m.state.Scheduled(s.Now())
	if len(drafts) == 0 {
		return nil
	}
	_, err := s.appendLocked(m, id, drafts)
	return err
}
func (s *State) BudgetStateOfDriver() string {
	if g := s.HeldBy(MissionHolder(s.ID)); g != nil {
		return s.BudgetState(g.Grant)
	}
	return ""
}
