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

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/process"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

// DriverCeiling captures which subscriptions and permissions the owner
// delegates by starting a process with automatic role starts.
func (b *Bench) DriverCeiling(pin work.ProcessPayload) *work.Ceiling {
	p := pin.Snapshot
	if p == nil || !slices.ContainsFunc(p.Rules, func(r process.Rule) bool { return r.Do.Start != "" || r.Do.Assign != "" }) {
		return nil
	}
	c := &work.Ceiling{Depth: 1, MaxChildren: 1, Permission: strings.ReplaceAll(pin.Ceiling.Permission, "_", "-")}
	if p.WIP != nil && p.WIP.Workers > 0 {
		c.MaxChildren = p.WIP.Workers
	}
	if p.Budgets != nil && p.Budgets.Mission != nil {
		c.BudgetUSD = p.Budgets.Mission.USD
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
		for b.ctx.Err() == nil {
			for _, m := range b.Work.Missions() {
				if m.Err != nil || m.State.Canceled || len(m.State.PendingActions) == 0 {
					continue
				}
				if err := b.drainMission(b.ctx, m.State.ID); err != nil && b.ctx.Err() == nil {
					log.Printf("mission driver %s: %v", m.State.ID, err)
				}
			}
			select {
			case <-b.ctx.Done():
				return
			case <-b.Work.Changes():
			}
		}
	}()
}

func (b *Bench) drainMission(ctx context.Context, id string) error {
	for ctx.Err() == nil {
		s, err := b.Work.Mission(id)
		if err != nil {
			return err
		}
		if s.Canceled || len(s.PendingActions) == 0 {
			return nil
		}
		intent := s.PendingActions[0]
		var a work.Action
		if err = json.Unmarshal(intent.Payload, &a); err != nil {
			return err
		}
		actor := work.Actor{Kind: work.ActorRule, Role: s.Process.Preset, Conversation: work.MissionHolder(id)}
		err = b.performRule(ctx, s, intent, a, actor)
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
				if latest.LiveChildren(g.Grant) >= g.Ceiling.MaxChildren {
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
