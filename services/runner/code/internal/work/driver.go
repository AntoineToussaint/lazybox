package work

import (
	"context"
	"fmt"
	"gopkg.in/yaml.v3"
	"slices"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/process"
)

const (
	NoticeDismissed       = "notice.dismissed"
	RuleIntent            = "rule.intent"
	RuleCompleted         = "rule.completed"
	RuleFailed            = "rule.failed"
	PhaseEntered          = "phase.entered"
	EscalationRaised      = "escalation.raised"
	NotificationRequested = "notification.requested"
)

// Action identifies one rule invocation. Its key is also the idempotency
// key for the command, conversation or message issued by the Runner.
type ruleSubject struct {
	Rule    int
	Subject string
}

type Action struct {
	TriggerRole  string         `json:"trigger_role,omitempty"`
	TriggerIndex int            `json:"trigger_index,omitempty"`
	Source       string         `json:"source,omitempty"`
	Key          string         `json:"key"`
	Rule         int            `json:"rule"`
	Task         string         `json:"task,omitempty"`
	Do           process.Action `json:"do"`
	From         string         `json:"from,omitempty"`
	To           string         `json:"to,omitempty"`
	Error        string         `json:"error,omitempty"`
}

func ruleVariables(s *State, e Event) map[string]any {
	payload, _ := decode[map[string]any](e)
	taskID := strings.TrimPrefix(e.Subject, "task:")
	if id, ok := payload["task"].(string); ok {
		taskID = id
	}
	task := map[string]any{"id": taskID}
	if t := s.Task(taskID); t != nil {
		evidence := []map[string]any{}
		for _, r := range t.Evidence {
			if a := t.Current(); a != nil && r.Attempt != a.ID {
				continue
			}
			item := map[string]any{"kind": r.Kind, "ref": r.Ref, "outcome": r.Outcome}
			if r.ExitCode != nil {
				item["exit"] = int64(*r.ExitCode)
			}
			evidence = append(evidence, item)
		}
		task["evidence"] = evidence
		task["repair"] = t.RetryRoot != ""
		task["repair_requested"] = s.repairRequested(t)
		report, reported := t.LastReport()
		task["reported"] = reported && (t.Current() == nil || report.Seq >= t.Current().StartSeq)
		task["delivery"] = "unverified"
		task["review_clean"] = false
		if a := t.Current(); a != nil {
			if t.Delivery.Attempt == a.ID {
				task["delivery"] = t.Delivery.Verdict
			}
			task["review_clean"] = t.Verdict.Attempt == a.ID && t.Verdict.Role == "reviewer" && t.Verdict.Verdict == "pass"
		}
		task["claims_evidence"] = len(t.Reports) > 0 && len(t.Reports[len(t.Reports)-1].Evidence) > 0
		task["retries_left"] = int64(s.RetriesLeft(taskID))
	}
	if e.Type == PlanProposed {
		if t, _ := s.ParentOf(e.Actor.Conversation); t != nil {
			task["id"] = t.ID
		}
	}
	vars := map[string]any{
		"event":   map[string]any{"id": e.ID, "type": e.Type, "seq": e.Seq},
		"mission": map[string]any{"id": s.ID, "phase": s.Phase, "has_plan": len(s.Plans) > 0, "all_reviewed": s.AllReviewed(), "autonomy": int64(s.Process.Autonomy)},
		"task":    task,
		"pr":      map[string]any{"checks_green": s.CanAccept(taskID)},
	}
	if kind, _, ok := strings.Cut(e.Type, "."); ok && kind != "pr" && kind != "task" && kind != "mission" {
		vars[kind] = payload
	}
	if e.Type == VerdictRecorded {
		payload["passed"] = payload["verdict"] == "pass"
		payload["failed"] = payload["verdict"] == "fail"
	}
	if gate, ok := payload["gate"].(string); ok {
		vars["gate"] = map[string]any{"id": gate}
	}
	return vars
}

// Decide evaluates the rules of the pinned snapshot against the state at
// this event. Errors are decisions too and are persisted by the caller.
func Decide(s *State, e Event, p *process.Process) []Action {
	if p == nil || s.Canceled || s.Accepted || (s.Process.ApprovalRequired && !s.ProcessAllowed) {
		return nil
	}
	var actions []Action
	for i, r := range p.Rules {
		if !slices.Contains(r.On, e.Type) {
			continue
		}
		vars := ruleVariables(s, e)
		task := vars["task"].(map[string]any)["id"].(string)
		if r.Do.RequestGate == "contract" && s.Process.Preset == "issue-to-pr" {
			g := s.HeldBy(MissionHolder(s.ID))
			if g == nil || !s.cleanCritique(s.PendingPlan(g.Grant)) {
				continue
			}
			task = ""
		}
		if s.Task(task) == nil {
			task = ""
		}
		a := Action{Key: fmt.Sprintf("%s/%d/0", e.ID, i), Rule: i, Task: task, Do: r.Do}
		if _, done := s.Event(a.Key); done {
			continue
		}
		if r.Limit > 0 && s.RuleCounts[ruleSubject{i, e.Subject}] >= r.Limit {
			continue
		}
		if r.If != "" {
			condition, err := process.CompileCondition(r.If, e.Type)
			if err == nil {
				var matches bool
				matches, err = condition.Eval(context.Background(), vars)
				if err == nil && !matches {
					continue
				}
			}
			if err != nil {
				a.Error = err.Error()
			}
		}
		actions = append(actions, a)
	}
	return actions
}

// repairRequested covers the interval between reserving the retry and
// creating its child as well as later observations on the replaced task.
func (s *State) repairRequested(t *Task) bool {
	if s.LatestRepair(t.ID) != t {
		return true
	}
	for _, intent := range s.PendingActions {
		action, ok := decode[Action](intent)
		if ok && action.Task == t.ID && action.Do.CreateTask == "fix" {
			return true
		}
	}
	return false
}

func (s *State) retryRoot(task string) string {
	if t := s.Task(task); t != nil && t.RetryRoot != "" {
		return t.RetryRoot
	}
	return task
}

func (s *State) RetriesLeft(task string) int {
	p := s.Process.Snapshot
	if p == nil || p.Budgets == nil || p.Budgets.Task == nil {
		return 0
	}
	return max(0, p.Budgets.Task.Retries-s.Retries[s.retryRoot(task)])
}

// driveEvent records intent before any side effect. Task gate requests are
// entirely local and commit in the same fsync as the report, so its caller
// can immediately show the gate. Other intents are drained after commit.
func driveEvent(s *State, source Event, events *[]Event, build func(Draft) (Event, error)) error {
	add := func(d Draft) error {
		e, err := build(d)
		if err != nil {
			return err
		}
		if err = s.apply(e); err != nil {
			return err
		}
		*events = append(*events, e)
		return nil
	}
	if source.Type == BudgetExhausted {
		budget, _ := decode[BudgetPayload](source)
		if s.BudgetResponse(s.Grant(budget.Grant)) == "stop" {
			return add(budgetCancellation(source))
		}
	}
	sources := []Event{source}
	if source.Type == MissionProcessPinned || source.Type == MissionProcessAllowed {
		sources = append(sources, s.Events[0])
	}
	for i := 0; i < len(sources); i++ {
		source := sources[i]
		for _, action := range Decide(s, source, s.Process.Snapshot) {
			if action.Do.CreateTask != "" && s.RetriesLeft(action.Task) <= 0 {
				action.Error = "task retry budget exhausted"
			}
			kind := RuleIntent
			if action.Error != "" {
				kind = RuleFailed
			}
			actor := Actor{Kind: ActorRule, Role: s.Process.Preset}
			draft := Draft{Type: kind, Subject: source.Subject, CausedBy: source.ID, Actor: actor, Idempotency: action.Key, Payload: action}
			if err := add(draft); err != nil {
				return err
			}
			if action.Do.RequestGate == "" || action.Error != "" || action.Task == "" {
				continue
			}
			intent := (*events)[len(*events)-1]
			g, open := s.Task(action.Task).OpenGate()
			if !open || g.Gate != action.Do.RequestGate {
				if err := add(Draft{Type: GateRequested, Subject: TaskSubject(action.Task), CausedBy: intent.ID, Actor: actor, Idempotency: action.Key + "/effect", Payload: GatePayload{Task: action.Task, Gate: action.Do.RequestGate}}); err != nil {
					return err
				}
				sources = append(sources, (*events)[len(*events)-1])
			}
			if err := add(Draft{Type: RuleCompleted, Subject: source.Subject, CausedBy: intent.ID, Actor: actor, Idempotency: action.Key + "/result", Payload: action}); err != nil {
				return err
			}
		}
	}
	return nil
}

type Notice struct {
	EventID, Text string
	Destinations  []string
}

func (s *State) foldDriver(e Event) error {
	if e.Actor.Kind != ActorRule {
		return refuse("only a process rule records %s", e.Type)
	}
	a, ok := decode[Action](e)
	rule, pinned := a.pinnedRule(s.Process.Snapshot)
	if !ok || a.Key == "" || !pinned {
		return refuse("invalid rule action")
	}
	switch e.Type {
	case RuleIntent:
		if e.Idempotency != a.Key || !a.Do.Equal(rule.Do) {
			return refuse("intent differs from its pinned rule")
		}
		if s.RuleCounts == nil {
			s.RuleCounts = map[ruleSubject]int{}
		}
		s.RuleCounts[ruleSubject{a.Rule, e.Subject}]++
		if a.Do.CreateTask != "" {
			if s.RetriesLeft(a.Task) <= 0 {
				return refuse("retry budget exhausted")
			}
			if s.Retries == nil {
				s.Retries = map[string]int{}
			}
			s.Retries[s.retryRoot(a.Task)]++
		}
		s.PendingActions = append(s.PendingActions, e)
	case RuleFailed, RuleCompleted:
		if e.Type == RuleFailed {
			s.Escalations = append(s.Escalations, a.Error)
			s.Notices = append(s.Notices, Notice{e.ID, a.Error, []string{"inbox", "desktop"}})
		}
		for i, intent := range s.PendingActions {
			if intent.Idempotency == a.Key {
				s.PendingActions = slices.Delete(s.PendingActions, i, i+1)
				break
			}
		}
	case EscalationRaised:
		s.Escalations = append(s.Escalations, a.Do.Escalate)
		s.Notices = append(s.Notices, Notice{e.ID, a.Do.Escalate, []string{"inbox", "desktop"}})
	case NotificationRequested:

		s.Notices = append(s.Notices, Notice{e.ID, strings.Join(rule.On, ", ") + " · " + e.Subject, a.Do.Notify})
	case PhaseEntered:
		if a.From != s.Phase || a.To == "" {
			return refuse("phase transition has no matching origin and destination")
		}
		s.Phase, s.PhaseSeq = a.To, e.Seq
	}
	return nil
}

// NextPhase checks the pinned exit gate against recorded evidence. A human
// decision must have happened in the current phase.
func (s *State) NextPhase(a Action) (string, error) {
	p := s.Process.Snapshot
	for i, phase := range p.Phases {
		if phase.ID != s.Phase {
			continue
		}
		target := a.Do.EnterPhase
		if a.Do.EnterNextPhase && i+1 < len(p.Phases) {
			target = p.Phases[i+1].ID
		}
		if !slices.ContainsFunc(p.Phases, func(x process.Phase) bool { return x.ID == target }) {
			return "", refuse("no such next phase")
		}
		if gate := p.SkippedHumanExit(i, target); gate != "" {
			return "", refuse("transition from %s to %s would skip human gate %s", phase.ID, target, gate)
		}
		def, ok := p.Gates.Get(phase.Exit)
		if !ok {
			return "", refuse("unknown exit gate %s", phase.Exit)
		}
		if def.Kind == "human" {
			for i := len(s.Events) - 1; i >= 0; i-- {
				event := s.Events[i]
				if event.Seq <= s.PhaseSeq {
					break
				}
				if event.Type == GatePassed || event.Type == GateRejected || event.Type == GateRequested {
					g, _ := decode[GatePayload](event)
					if g.Gate == phase.Exit && g.Task == a.Task {
						if event.Type != GatePassed || event.Actor.Kind != ActorHuman {
							break
						}
						return target, nil
					}
				}
			}
		} else if def.When != "" {
			cond, err := process.CompileGateCondition(def.When)
			if err != nil {
				return "", err
			}
			passed, err := cond.Eval(context.Background(), ruleVariables(s, Event{Subject: TaskSubject(a.Task)}))
			if err != nil {
				return "", err
			}
			if passed {
				return target, nil
			}
		}
		return "", refuse("phase %s still waits at %s", s.Phase, phase.Exit)
	}
	return "", refuse("mission has no current phase")
}

// ExplainRule returns the exact reaction from the process this mission pinned.
func (s *State) ExplainRule(e Event) (string, string) {
	if e.Actor.Kind != ActorRule {
		return "", ""
	}
	a, ok := decode[Action](e)
	if !ok || a.Key == "" {
		return "", ""
	}
	r, ok := a.pinnedRule(s.Process.Snapshot)
	if !ok {
		return "", ""
	}
	path := fmt.Sprintf("rules[%d]", a.Rule)
	var definition any = r
	if a.TriggerRole != "" {
		path = fmt.Sprintf("roles.%s.triggers[%d]", a.TriggerRole, a.TriggerIndex)
		role, _ := s.Process.Snapshot.Roles.Get(a.TriggerRole)
		definition = role.Triggers[a.TriggerIndex]
	}
	raw, err := yaml.Marshal(definition)
	if err != nil {
		return "", ""
	}
	return path, strings.TrimSpace(string(raw))
}

// Causes follows backward pointers beyond the board's recent-event window.
func (s *State) Causes(id string) []Event {
	var chain []Event
	for i := len(s.Events) - 1; i >= 0 && id != ""; i-- {
		e := s.Events[i]
		if e.ID == id {
			chain = append(chain, e)
			id = e.CausedBy
		}
	}
	return chain
}
