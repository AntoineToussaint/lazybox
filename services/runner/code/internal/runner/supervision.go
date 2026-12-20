package runner

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
)

// Workspace policy and the conversations enrolled in it commit together in
// follow-through.json. Conversation IDs never contain a slash.
type WorkspacePolicy struct {
	Mode            string
	ArchiveWhenDone bool
}

func (b *Bench) Supervision(workspace string) WorkspacePolicy {
	b.follow.Lock()
	defer b.follow.Unlock()
	return b.follow.states["workspace/"+workspace].Policy
}

func followStart(e *Execution, source string) FollowState {
	return FollowState{Workspace: e.CollectionID, Source: source, Enabled: true, State: "waiting", Reason: "Checking progress", ChangedAt: time.Now().UnixMilli()}
}

func automaticOptions(e *Execution) (accounts.Options, bool) {
	e.activity.Lock()
	defer e.activity.Unlock()
	o := e.Options
	return o, o.Workflow != "plan" && o.BehaviorProfile != accounts.CheckInFirst
}

func (b *Bench) enroll(e *Execution) error {
	o, eligible := automaticOptions(e)
	if e.CollectionID == "" || e.Purpose != agent.Coding || o.DisableAutoContinue || !eligible {
		return nil
	}
	f := &b.follow
	f.Lock()
	defer f.Unlock()
	id := conversationOf(e)
	if _, exists := f.states[id]; exists {
		return nil
	}
	mode := f.states["workspace/"+e.CollectionID].Policy.Mode
	source := "workspace"
	if o.Permission == "yolo" {
		source = "full_access"
	} else if mode == "" {
		return nil
	}
	s := followStart(e, source)
	// Before the first checklist there is no work for the supervisor to do.
	s.State, s.Reason = "", ""
	return f.save(id, s)
}

// SetSupervision never sweeps in dormant conversations. The owner can
// include one current conversation explicitly when enabling a workspace.
func (b *Bench) SetSupervision(workspace, session, mode string, archive bool) error {
	if mode != "supervised" && mode != "paused" && mode != "off" {
		return errors.New("choose supervised, paused or off")
	}
	ws, err := b.Collections.Get(workspace)
	if err != nil {
		return err
	}
	if ws.State != "ready" || ws.OwnershipUncertain {
		return errors.New("workspace is not ready")
	}
	if b.Planned != nil {
		if id, _, _ := b.Planned.Workspace(workspace); id != "" {
			return errors.New("Mission controls this workspace")
		}
	}
	var selected *Execution
	if session != "" {
		selected, err = b.Get(session)
		if err != nil || selected.CollectionID != workspace || selected.Purpose != agent.Coding || selected.Archived || selected.Engine.Snapshot().Closed || mode != "supervised" {
			return errors.New("choose a live coding conversation in this workspace")
		}
		if _, eligible := automaticOptions(selected); !eligible {
			return errors.New("respect plan and check-in checkpoints")
		}
		if mid, _ := b.PlannedPrincipal(session); mid != "" {
			return errors.New("Mission controls this conversation")
		}
	}
	f := &b.follow
	f.Lock()
	defer f.Unlock()
	key := "workspace/" + workspace
	next := maps.Clone(f.states)
	if mode == "off" {
		delete(next, key)
		for id, s := range next {
			if s.Workspace == workspace && s.Source == "workspace" {
				delete(next, id)
			}
		}
	} else {
		next[key] = FollowState{Policy: WorkspacePolicy{Mode: mode, ArchiveWhenDone: archive}}
		if selected != nil {
			id := conversationOf(selected)
			if _, exists := next[id]; !exists {
				next[id] = followStart(selected, "workspace")
			}
		}
	}
	return f.commit(next)
}

// Rotate dispatch order. The same checkout gets at most one automatic
// writer and at most two workspaces spend automatic turns concurrently.
func (b *Bench) superviseTick() {
	all := b.List()
	if len(all) == 0 {
		b.archiveFinished()
		return
	}
	b.follow.Lock()
	workspaces := map[string]bool{}
	for _, e := range all {
		if b.follow.states[conversationOf(e)].Enabled {
			workspaces[e.CollectionID] = true
		}
	}
	start := b.follow.cursor % len(all)
	b.follow.cursor = start + 1
	b.follow.Unlock()
	busy := map[string]bool{}
	active := 0
	for _, e := range all {
		if e.Archived || !workspaces[e.CollectionID] {
			continue
		}
		snap := e.Engine.Snapshot()
		if snap.Closed {
			continue
		}
		if snap.Busy || snap.Queued > 0 || b.runningCommands(e.ID) {
			busy[e.CollectionID] = true
			if s := b.Follow(e); s.Enabled && s.Turn != "" && snap.Busy {
				active++
			}
		}
	}

	for i := range all {
		if b.Stopping() {
			return
		}
		e := all[(start+i)%len(all)]
		s := b.Follow(e)
		if !s.Enabled {
			continue
		}
		policy := b.Supervision(e.CollectionID)
		if policy.Mode == "paused" {
			continue
		}
		// A busy conversation can still report its own state to the UI.
		if (busy[e.CollectionID] || active >= 2) && !e.Engine.Snapshot().Busy && !b.runningCommands(e.ID) {
			continue
		}
		b.supervise(e, s)
		if after := b.Follow(e); after.Turn != s.Turn && after.Enabled {
			busy[e.CollectionID] = true
			active++
		}
	}
	b.archiveFinished()
}

// Archive is opt-in and never ends a session. Recheck the checklist
// revisions and let Collections test ownership under its own lock.
func (b *Bench) archiveFinished() {
	f := &b.follow
	f.Lock()
	var candidates []string
	for key, s := range f.states {
		if s.Policy.Mode == "supervised" && s.Policy.ArchiveWhenDone {
			candidates = append(candidates, strings.TrimPrefix(key, "workspace/"))
		}
	}
	f.Unlock()
	for _, ws := range candidates {
		if b.tryArchive(ws) {
			b.Archived(b.ctx, ws, "", "supervision")
		}
	}
}
func (b *Bench) tryArchive(ws string) bool {
	w, err := b.Collections.Get(ws)
	if err != nil || w.State != "ready" || w.OwnershipUncertain {
		return false
	}
	for _, owner := range w.OwnerExecutionIDs {
		if b.Active(owner) {
			return false
		}
	}
	f := &b.follow
	f.Lock()
	defer f.Unlock()
	key := "workspace/" + ws
	p := f.states[key].Policy
	if p.Mode != "supervised" || !p.ArchiveWhenDone {
		return false
	}
	found := false
	for id, s := range f.states {
		if s.Workspace != ws {
			continue
		}
		if s.State != "done" || s.Enabled || s.Artifact == "" || s.Request == 0 {
			return false
		}
		list := b.Artifacts.ChecklistFor(ws, s.Execution, id)
		if list.ID != s.Artifact || list.Version != s.Version {
			return false
		}
		found = true
	}
	if !found {
		return false
	}
	// Consume the one-shot intent first. Never retry an ambiguous write.
	p.ArchiveWhenDone = false
	if f.save(key, FollowState{Policy: p}) != nil {
		return false
	}
	if _, err = b.Collections.Archive(ws, b.Active); err != nil {
		if errors.Is(err, collections.ErrOwnerActive) {
			p.ArchiveWhenDone = true
			_ = f.save(key, FollowState{Policy: p})
			return false
		}
		fmt.Printf("workspace %s automatic archive: %v\n", ws, err)
		return false
	}
	return true
}

// Store the shared allowance and turn reservation in one atomic write. A
// restart or subscription switch cannot spend the same allowance twice.
const budgetKey = "supervision/hour"
const hourlyTurns = 24

var errHourlyLimit = errors.New("automatic turn allowance exhausted")

func (f *followStore) reserve(id string, s FollowState, now time.Time) error {
	next := maps.Clone(f.states)
	if next["workspace/"+s.Workspace].Policy.Mode == "supervised" {
		var recent []int64
		for _, at := range next[budgetKey].Reservations {
			if at > now.Add(-time.Hour).Unix() {
				recent = append(recent, at)
			}
		}
		if len(recent) >= hourlyTurns {
			wait := next[id]
			wait.State, wait.Reason = "waiting", "Shared automatic turn limit reached"
			wait.Next, wait.RetryAt, wait.Observed = s.Next, recent[0]+3600, s.Observed
			wait.Artifact, wait.Version = s.Artifact, s.Version
			if err := f.save(id, wait); err != nil {
				return err
			}
			return errHourlyLimit
		}
		next[budgetKey] = FollowState{Reservations: append(recent, now.Unix())}
	}
	s.ChangedAt = now.UnixMilli()
	next[id] = s
	return f.commit(next)
}
