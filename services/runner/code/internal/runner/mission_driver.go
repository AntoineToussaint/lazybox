package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/process"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

// DriverCeiling captures which subscriptions and permissions the owner
// delegates by starting a process with automatic role starts.
func (b *Bench) DriverCeiling(pin work.ProcessPayload) *work.Ceiling {
	p := pin.Snapshot
	if p == nil {
		return nil
	}
	auto := slices.ContainsFunc(p.Rules, func(r process.Rule) bool { return r.Do.Start != "" || r.Do.Assign != "" })
	for _, name := range p.Roles.Keys {
		role, _ := p.Roles.Get(name)
		if slices.ContainsFunc(role.Triggers, func(t process.Trigger) bool { return t.Mode != "manual" && (t.Every > 0 || t.After > 0) }) {
			auto = true
			break
		}
	}
	if !auto {
		return nil
	}
	c := &work.Ceiling{Depth: 1, MaxChildren: 1, Permission: strings.ReplaceAll(pin.Ceiling.Permission, "_", "-")}
	if p.WIP != nil && p.WIP.Workers > 0 {
		c.MaxChildren = p.WIP.Workers
	}
	if p.Budgets != nil && p.Budgets.Mission != nil {
		c.BudgetUSD = p.Budgets.Mission.USD
		// With warn the process amount is advisory. The delegated grant
		// still enforces the owner's spending ceiling.
		if p.Budgets.OnExhausted == "warn" && pin.Ceiling.Budgets != nil && pin.Ceiling.Budgets.Mission != nil {
			c.BudgetUSD = pin.Ceiling.Budgets.Mission.USD
		}
	}
	for _, profile := range b.Profiles() {
		if slices.Contains(pin.Ceiling.Providers, profile.Provider) {
			c.Profiles = append(c.Profiles, profile.ID)
		}
	}
	return c
}

// StartMissionDriver is called once, after the Runner has adopted sessions.
// The channel only wakes the loop. All work, including unacknowledged effects,
// is recovered from the journal before waiting for another change.
func (b *Bench) StartMissionDriver() {
	if b.Work == nil {
		return
	}
	b.watchers.Add(1)
	go func() {
		defer b.watchers.Done()
		clock := time.NewTicker(time.Second)
		defer clock.Stop()
		for b.ctx.Err() == nil && !b.Work.Frozen() {
			for _, m := range b.Work.Missions() {
				if m.Err != nil {
					continue
				}
				state := m.State
				if !state.Canceled && len(state.Scheduled(b.Work.Now())) > 0 {
					if err := b.Work.Schedule(state.ID); err != nil {
						log.Printf("mission schedule %s: %v", state.ID, err)
					}
				}
				if state.Stopped {
					continue
				}
				if !state.Canceled {
					intent, _, err := nextMissionAction(state)
					if err == nil && intent == nil && !state.HasPendingBoardPost() {
						continue
					}
				}
				ctx, cancel := context.WithCancel(b.ctx)
				if _, busy := b.missionDrains.LoadOrStore(state.ID, cancel); busy {
					cancel()
					continue
				}
				b.watchers.Add(1)
				go func(id string) {
					defer b.watchers.Done()
					defer b.missionDrains.Delete(id)
					defer cancel()
					b.legacyIntake.RLock()
					defer b.legacyIntake.RUnlock()
					if b.Work.Frozen() {
						return
					}
					unlock := b.orch().lock("drive/" + id)
					defer unlock()
					err := b.drainMission(ctx, id)
					if err != nil && ctx.Err() == nil {
						log.Printf("mission driver %s: %v", id, err)
					}
				}(state.ID)
			}
			select {
			case <-b.ctx.Done():
				return
			case <-b.Work.Changes():
			case <-clock.C:
			}
		}
	}()
}

func paidAction(a work.Action) bool {
	return a.Do.Start != "" || a.Do.Assign != "" || a.Do.Wake != "" || a.Do.Send != ""
}

// nextMissionAction preserves order within the eligible queue while a held
// grant parks its paid work. The watcher uses the same test as the drain.
func nextMissionAction(s *work.State) (*work.Event, work.Action, error) {
	held := len(s.PendingActions) > 0 && s.BudgetStateOfDriver() == "exhausted"
	for i := range s.PendingActions {
		intent := &s.PendingActions[i]
		var action work.Action
		if err := json.Unmarshal(intent.Payload, &action); err != nil {
			return nil, work.Action{}, err
		}
		if !held || !paidAction(action) {
			return intent, action, nil
		}
	}
	return nil, work.Action{}, nil
}

func (b *Bench) drainMission(ctx context.Context, id string) error {
	for ctx.Err() == nil {
		s, err := b.Work.Mission(id)
		if err != nil {
			return err
		}
		if s.Canceled {
			return b.stopMission(ctx, s)
		}
		if err := b.deliverBoardPosts(ctx, s); err != nil {
			return err
		}
		intent, a, err := nextMissionAction(s)
		if err != nil || intent == nil {
			return err
		}
		actor := work.Actor{Kind: work.ActorRule, Role: s.Process.Preset, Conversation: work.MissionHolder(id)}
		err = b.performRule(ctx, s, *intent, a, actor)
		if err != nil && paidAction(a) {
			if current, readErr := b.Work.Mission(id); readErr == nil && (current.Canceled || current.BudgetStateOfDriver() == "exhausted") {
				continue
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		kind := work.RuleCompleted
		if err != nil {
			kind = work.RuleFailed
			a.Error = err.Error()
		}
		_, _, err = b.Work.Append(id, work.Draft{Type: kind, Subject: intent.Subject, Actor: actor, CausedBy: intent.ID, Idempotency: a.Key + "/result", Payload: a})
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (b *Bench) performRule(ctx context.Context, s *work.State, intent work.Event, a work.Action, actor work.Actor) error {
	effect := a.Key + "/effect"
	record := func(kind string, body any) error {
		_, _, err := b.Work.Append(s.ID, work.Draft{Type: kind, Subject: intent.Subject, Actor: actor, CausedBy: intent.ID, Idempotency: effect, Payload: body})
		return err
	}
	switch {
	case a.Do.Wake != "":
		name := a.Do.Wake
		stall := a.Source == process.Stall
		for _, t := range s.Tasks {
			at := t.Current()
			if at == nil || at.Ended || at.Role != name || (stall && t.ID != a.Task) {
				continue
			}
			child, err := b.Get(at.Execution)
			if err != nil {
				return err
			}
			_, err = b.deliverAgentMessage(ctx, child, effect, fmt.Sprintf("Mission %s triggered %s on %s. Inspect its current state.", s.ID, a.Source, intent.Subject), agent.Origin{Kind: agent.OriginAgentBrief, Summary: "Mission trigger"}, work.PromptSource{Kind: work.SourceMission, Mission: s.ID, Task: a.Task})
			return err
		}
		// A queued stall may outlive its attempt. Only a mission-wide timer
		// or an explicit role wake can start a missing role.
		if stall {
			return nil
		}
		a.Task = ""
		return b.startRuleRole(ctx, s, a, name, actor, intent.ID)
	case a.Do.Publish == "pull_request":
		return b.publishMission(ctx, s, intent, a, actor)
	case a.Do.RequestGate != "":
		if a.Task == "" {
			intent.Subject = work.MissionSubject
		}
		return record(work.GateRequested, work.GatePayload{Gate: a.Do.RequestGate, Task: a.Task})
	case a.Do.EnterNextPhase || a.Do.EnterPhase != "":
		return record(work.PhaseEntered, a)
	case a.Do.Escalate != "":
		return record(work.EscalationRaised, a)
	case len(a.Do.Notify) > 0:
		return record(work.NotificationRequested, a)
	case a.Do.CreateTask == "fix":
		t := s.Task(a.Task)
		if t == nil {
			return errors.New("a fix needs its source task")
		}
		_, id, err := b.Work.AddFix(s.ID, actor, effect, intent.ID, t)
		if err != nil || a.Do.Assign == "" {
			return err
		}
		if at := t.Current(); at != nil && !at.Ended {
			if err := b.StopExecution(ctx, at.Execution); err != nil {
				return err
			}
			if _, _, err := b.Work.Append(s.ID, work.Draft{Subject: work.TaskSubject(t.ID), Type: work.AttemptEnded, Actor: actor, CausedBy: intent.ID, Idempotency: effect + "/handoff", Payload: work.AttemptPayload{Task: t.ID, Attempt: at.ID, Outcome: "handoff"}}); err != nil {
				return err
			}
		}
		a.Task = id
		return b.startRuleRole(ctx, s, a, a.Do.Assign, actor, intent.ID)
	case a.Do.Start == "reviewer" || a.Do.Start == "verifier" || a.Do.Start == "critic":
		return b.startRuleReview(ctx, s, a, intent.ID)
	case a.Do.Start == "worker" && len(s.Plans) > 0 && (a.Task == "" || s.Process.Preset == "issue-to-pr"):
		for _, p := range s.Plans {
			if p.State != work.PlanStateApproved {
				continue
			}
			for _, entry := range p.Tasks {
				latest, err := b.Work.Mission(s.ID)
				if err != nil {
					return err
				}
				g := latest.Grant(p.Grant)
				if g == nil {
					return ErrNoGrant
				}
				limit := g.Ceiling.MaxChildren
				if w := latest.Process.Snapshot.WIP; w != nil && w.WritersPerRepo > 0 {
					limit = min(limit, w.WritersPerRepo)
				}
				if latest.LiveChildren(g.Grant) >= limit {
					return nil
				}
				t := latest.Task(p.Created[entry.Key])
				if t == nil || t.Current() != nil || !latest.ReadyAfterReview(t) {
					continue
				}
				child := a
				child.Task = t.ID
				child.Key = a.Key + "/" + t.ID
				if err := b.startRuleRole(ctx, s, child, "worker", actor, intent.ID); err != nil {
					return err
				}
			}
		}
		return nil
	case a.Do.Start != "":
		return b.startRuleRole(ctx, s, a, a.Do.Start, actor, intent.ID)
	case a.Do.Send != "" || a.Do.Stop != "":
		t := s.Task(a.Task)
		if t == nil {
			for _, candidate := range s.Tasks {
				if at := candidate.Current(); at != nil && !at.Ended && at.Role == firstOf(a.Do.Send, a.Do.Stop) {
					t = candidate
					break
				}
			}
		}
		if t == nil || t.Current() == nil {
			return errors.New("no target conversation on the task")
		}
		at := t.Current()
		role := firstOf(a.Do.Send, a.Do.Stop)
		if firstOf(at.Role, "worker") != role {
			return fmt.Errorf("task has no active %s", role)
		}
		if at.Ended {
			if a.Do.Stop != "" {
				return nil
			}
			return errors.New("role attempt has ended")
		}
		child, err := b.Get(at.Execution)
		if err != nil {
			return err
		}
		if a.Do.Stop != "" {
			if err = b.StopExecution(ctx, child.ID); err != nil {
				return err
			}
			_, _, err = b.Work.Append(s.ID, work.Draft{Type: work.AttemptEnded, Subject: work.TaskSubject(t.ID), Actor: actor, CausedBy: intent.ID, Idempotency: effect, Payload: work.AttemptPayload{Task: t.ID, Attempt: at.ID, Outcome: "stopped"}})
			return err
		}
		msg := a.Do.Text
		if a.Do.Snippet != "" {
			msg, err = b.ruleSnippet(ctx, a.Do.Snippet)
			if err != nil {
				return err
			}
		}
		_, err = b.deliverAgentMessage(ctx, child, effect, msg, agent.Origin{Kind: agent.OriginAgentBrief, Summary: "Mission rule", Detail: role}, work.PromptSource{Kind: work.SourceMission, Mission: s.ID, Task: t.ID})
		return err
	}
	return fmt.Errorf("unsupported action in pinned rule %d", a.Rule)
}

func (b *Bench) startRuleRole(ctx context.Context, s *work.State, a work.Action, name string, actor work.Actor, cause string) error {
	g := s.HeldBy(work.MissionHolder(s.ID))
	if g == nil {
		return errors.New("mission has no live driver grant")
	}
	unlock := b.orch().lock(g.Grant)
	defer unlock()
	s, err := b.Work.Mission(s.ID)
	if err != nil {
		return err
	}
	if !s.Live(s.Grant(g.Grant)) {
		return ErrNoGrant
	}
	key := a.Key + "/spawn"
	if e, ok := s.Event(key); ok {
		var reserved work.AttemptPayload
		if err = json.Unmarshal(e.Payload, &reserved); err != nil {
			return err
		}
		t := s.Task(reserved.Task)
		if t == nil || t.Current() == nil || t.Current().ID != reserved.Attempt {
			return errors.New("reserved assignment was superseded")
		}
		if !t.Current().Started.IsZero() {
			return nil
		}
		return b.finishPinnedDispatch(ctx, nil, s, t, t.Current())
	}
	role, ok := s.Process.Snapshot.Roles.Get(name)
	if !ok {
		return fmt.Errorf("unknown role %s", name)
	}
	entry, plan := s.ApprovedTaskPlan(g.Grant, a.Task)
	if err = b.checkBudget(ctx, s, g, entry.EstimateUSD, nil); err != nil {
		return err
	}
	if err = b.checkReview(s, g, nil); err != nil {
		return err
	}
	if s.Workspace == "" || b.Collections == nil {
		return errors.New("a rule-started agent needs a mission workspace")
	}
	profiles := b.Profiles()
	profile := ""
	for _, provider := range role.Provider {
		for _, p := range profiles {
			if p.Provider == provider && slices.Contains(g.Ceiling.Profiles, p.ID) {
				profile = p.ID
				break
			}
		}
		if profile != "" {
			break
		}
	}
	if profile == "" {
		return fmt.Errorf("no allowed subscription for role %s", name)
	}
	permission := work.NarrowerPermission(g.Ceiling.Permission, strings.ReplaceAll(role.Permission, "_", "-"))
	title, brief := s.Title, s.Brief
	if task := s.Task(a.Task); task != nil {
		title, brief = task.Title, task.Brief
	}
	instructions, err := b.ruleInstructions(s, role)
	if err != nil {
		return err
	}
	d := &work.Dispatch{Cause: cause, Title: title, Brief: brief, Model: role.Model, Effort: role.Effort, ParentTitle: "Mission driver", Instructions: instructions}
	if d.Model == "default" {
		d.Model = ""
	}
	d.Brief = title + "\n\n" + brief
	if p := plan; p != nil {
		if entry.Permission != "" {
			permission = work.NarrowerPermission(permission, entry.Permission)
		}
		if p.Contract != nil {
			d.Brief += fmt.Sprintf("\n\nApproved contract %s@%d\n%s", p.Contract.Artifact, p.Contract.Version, strings.Join(p.Contract.Criteria, "\n"))
		}
	}

	if name == "planner" && s.Origin != nil {
		d.Brief += "\n\n" + b.missionItemContext(ctx, s.Origin)
	}
	workspace := s.Workspace
	if t := s.Task(a.Task); t != nil && t.RetryRoot != "" {
		root := s.Task(t.RetryRoot)
		if root == nil || root.Current() == nil {
			return errors.New("original worker workspace is missing")
		}
		workspace = root.Current().Workspace
	} else if permission != work.PermissionReadOnly {
		if plan != nil && entry.Workspace == "pinned" {
			d.Baseline = plan.Baseline
		} else {
			d.Baseline, err = b.planBaseline(ctx, s.Workspace)
		}
		if err != nil {
			return err
		}
		workspace = commands.ID()
	}
	execution := commands.ID()
	state, task, _, err := b.Work.Spawn(s.ID, actor, key, a.Task, title, brief, work.AttemptPayload{Dispatch: d, Conversation: execution, Execution: execution, Workspace: workspace, Parent: g.Holder, Grant: g.Grant, Role: name, Permission: permission, Profile: profile})
	if err != nil {
		return err
	}
	t := state.Task(task)
	return b.finishPinnedDispatch(ctx, nil, state, t, t.Current())
}

func (b *Bench) ruleInstructions(s *work.State, r *process.Role) (string, error) {
	i := r.Instructions
	if i == nil {
		return "", nil
	}
	if i.Text != "" {
		return i.Text, nil
	}
	if i.Snippet != "" {
		return b.ruleSnippet(b.ctx, i.Snippet)
	}
	paths := []string{i.File}
	if i.Agent != "" {
		paths = process.AgentFileCandidates(i.Agent)
	}
	c, err := b.Collections.Get(s.Workspace)
	if err != nil {
		return "", err
	}
	for _, m := range c.Members {
		if s.Process.Repository != "" && s.Process.RepositoryLayer().Source != m.Name+"/"+process.RepositoryFile {
			continue
		}
		root, err := os.OpenRoot(m.Path)
		if err != nil {
			return "", err
		}
		for _, path := range paths {
			data, err := readBounded(root, path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				root.Close()
				return "", err
			}
			if len(data) > process.MaxFileBytes {
				root.Close()
				return "", errors.New("role instructions exceed the process file size limit")
			}
			root.Close()
			return string(data), nil
		}
		root.Close()
	}
	if s.Process.Preset == process.IssueToPR {
		return process.BuiltinInstructions(i.File), nil
	}
	return "", nil
}

// CancelMission commits the stop before interrupting any running effect.
// Adoption retries unfinished cleanup from the same cancellation record.
func (b *Bench) CancelMission(ctx context.Context, id, key, reason string) (*work.State, error) {
	s, err := b.Work.Mission(id)
	if err != nil {
		return nil, err
	}
	if !s.Canceled {
		s, err = b.Work.CancelMission(id, work.Human, key, reason)
		if err != nil {
			return nil, err
		}
	}
	b.interruptMission(id)
	unlock := b.orch().lock("drive/" + id)
	defer unlock()
	if err = b.stopMission(ctx, s); err != nil {
		return nil, err
	}
	return b.Work.Mission(id)
}
func (b *Bench) interruptMission(id string) {
	if cancel, ok := b.missionDrains.Load(id); ok {
		cancel.(context.CancelFunc)()
	}
}

func (b *Bench) stopMission(ctx context.Context, s *work.State) error {
	if s.Stopped {
		return nil
	}
	var failures []error
	for _, t := range s.Tasks {
		for _, at := range t.Attempts {
			if b.Reviews != nil {
				for _, m := range b.Reviews.RunsOf(at.Conversation, at.Execution) {
					if m.Run.Mission != s.ID || m.Run.ReviewAttempt != at.ID {
						continue
					}
					if m.Run.InProgress() {
						_, _, err := b.CancelReview(ctx, m.Workspace, m.Run.ID, "Mission canceled")
						failures = append(failures, err)
					} else if b.Active(m.Run.ReviewerSession) {
						failures = append(failures, b.StopExecution(ctx, m.Run.ReviewerSession))
					}
				}
			}
			if at.Execution != "" && !at.Ended && b.Active(at.Execution) {
				failures = append(failures, b.StopExecution(ctx, at.Execution))
			}
		}
	}
	for _, c := range s.Candidates {
		// During a check the journal knows the candidate workspace before it
		// knows the completed command ID. Use the command manager's ownership.
		for _, status := range b.Commands.ListWorkspace(c.ID) {
			if status.Spec.Kind != "integration" || status.Done {
				continue
			}
			cmd, err := b.Commands.Get(status.ID)
			if err == nil {
				err = cmd.Cancel()
			}
			if err == nil {
				_, err = cmd.Wait(ctx)
			}
			failures = append(failures, err)
		}
	}
	if err := errors.Join(failures...); err != nil {
		return err
	}
	_, _, err := b.Work.Append(s.ID, work.Draft{Type: work.MissionStopped, Subject: work.MissionSubject, Actor: work.Actor{Kind: work.ActorLazybox}, Idempotency: "mission/stopped", CausedBy: s.Events[len(s.Events)-1].ID})
	return err
}

func (b *Bench) deliverBoardPosts(ctx context.Context, s *work.State) error {
	for _, m := range s.Messages {
		for _, target := range s.PendingBoardTargets(m) {
			status := b.boardDeliveryStatus(ctx, s, m, target)
			if err := ctx.Err(); err != nil {
				return err
			}
			if status == m.Receipts[target.Attempt] {
				continue
			}
			_, _, err := b.Work.Append(s.ID, work.Draft{Subject: work.MessageSubject(m.Message), Type: work.BoardReceived, Actor: work.Actor{Kind: work.ActorLazybox}, CausedBy: m.Message, Payload: work.BoardReceipt{Message: m.Message, Task: target.Task, Attempt: target.Attempt, Status: status}})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *Bench) boardDeliveryStatus(ctx context.Context, s *work.State, m *work.Message, target work.BoardTarget) string {
	receiver, err := b.Get(target.Conversation)
	if err != nil {
		return "Failed: conversation unavailable"
	}
	receiver, err = b.latest(receiver)
	if err != nil {
		return "Failed: conversation unavailable"
	}
	key := "board-" + m.Message + "-" + target.Conversation
	text := fmt.Sprintf("[Mission board · decision #%d from the owner]\n%s", m.Seq, m.Text)
	var origin *agent.Origin
	if m.From != "" {
		text = fmt.Sprintf("[Mission board · post #%d from agent %s]\n%s", m.Seq, m.FromLabel, m.Text)
		origin = &agent.Origin{Kind: agent.OriginAgentNote, From: m.FromLabel, Conversation: m.From, Summary: m.FromLabel + " posted to the mission board"}
	}
	if m.Shared {
		if origin == nil {
			origin = &agent.Origin{Kind: "mission_post", From: "You", Summary: "You posted to the mission discussion"}
		}
		origin.MissionID = s.ID
		origin.BoardPostID = m.Message
		text += fmt.Sprintf("\n\nReply on the shared board: lazybox mission board --mission %s --reply %s post \"your reply\"", s.ID, m.Message)
	}
	runtime, ok := receiver.Engine.(interface {
		OperationReceipt(context.Context, string) (agent.Receipt, bool, error)
	})
	if !ok {
		return "Failed: conversation cannot report delivery"
	}
	receipt, known, err := runtime.OperationReceipt(ctx, key)
	if err != nil {
		return "Failed: receipt lookup: " + err.Error()
	}
	status := "Delivery unconfirmed"
	if !known && m.Receipts[target.Attempt] != "Queued" {
		receipt, err = receiver.Engine.Apply(ctx, agent.Operation{ID: key, Kind: agent.Message, Text: text, Origin: origin})
		if err != nil {
			if strings.HasPrefix(m.Receipts[target.Attempt], "Retrying: ") {
				return "Failed: " + err.Error()
			}
			return "Retrying: " + err.Error()
		}
		known = true
	}
	if known {
		switch receipt.Delivery {
		case "accepted", "queued":
			status = "Queued"
		case "failed", "canceled_before_delivery":
			status = "Failed: " + receipt.Delivery + " " + receipt.Error
		case "acknowledged":
			status = "Acknowledged by provider"
		default:
			status = receipt.Delivery
		}
		if status == "" {
			status = "Delivery unconfirmed"
		}
		if m.Receipts[target.Attempt] == "" || strings.HasPrefix(m.Receipts[target.Attempt], "Retrying: ") {
			source := work.PromptSource{Kind: work.SourceMission, Mission: s.ID, Task: target.Task}
			if m.From != "" {
				source.Kind = work.SourceAgent
			}
			b.RecordPrompt(receiver, key, text, source)
		}
	}
	return status
}
