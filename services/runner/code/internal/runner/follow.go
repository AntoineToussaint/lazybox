package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitpublish"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/engine"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

// FollowState belongs to the conversation across provider restarts. Reserve
// each completed turn on disk before submitting a wake. An ambiguous crash
// leaves a visible pause instead of spending twice.
type FollowState struct {
	EvidenceRetries           int
	EvidenceDue               int64
	Verified                  []string
	Artifact                  string
	Version                   uint32
	Enabled                   bool
	State, Reason, Next, Turn string
	Attempts                  uint32
	Best, Stalls              int
	RetryAt                   int64
	Observed                  uint64
}
type followStore struct {
	sync.Mutex
	path   string
	states map[string]FollowState
}

func (f *followStore) load(root string) error {
	f.path = filepath.Join(root, "follow-through.json")
	f.states = map[string]FollowState{}
	data, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &f.states); err != nil {
		return err
	}
	// Previous versions persisted manual Stop as a system pause.
	for id, state := range f.states {
		if !state.Enabled && state.State == "paused" && state.Reason == "Stopped by you" {
			delete(f.states, id)
		}
	}
	return nil
}

func (f *followStore) save(id string, s FollowState) error {
	old := f.states[id]
	if reflect.DeepEqual(old, s) {
		return nil
	}
	f.states[id] = s
	data, err := json.Marshal(f.states)
	if err == nil {
		err = atomicfile.WriteFile(f.path, data)
	}
	if err != nil {
		f.states[id] = old
	}
	return err
}

func (b *Bench) Follow(e *Execution) FollowState {
	b.follow.Lock()
	defer b.follow.Unlock()
	return b.follow.states[conversationOf(e)]
}

func (b *Bench) SetFollow(e *Execution, on bool) error {
	b.follow.Lock()
	defer b.follow.Unlock()
	id := conversationOf(e)
	old := b.follow.states[id]
	if !on {
		if !old.Enabled {
			return nil
		}
		return b.follow.save(id, FollowState{})
	}
	if old.Enabled {
		return nil
	}
	if e.Archived || e.Purpose != agent.Coding || e.CollectionID == "" || e.Engine.Snapshot().Closed {
		return errors.New("requires a live coding conversation in a workspace")
	}
	return b.follow.save(id, FollowState{Enabled: true, State: "waiting", Reason: "Checking progress"})
}

func (b *Bench) startFollow() error {
	if err := b.follow.load(b.Config.State); err != nil {
		return err
	}
	b.watchers.Add(1)
	go func() {
		defer b.watchers.Done()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-b.ctx.Done():
				return
			case <-ticker.C:
				for _, e := range b.List() {
					if b.Stopping() {
						return
					}
					if s := b.Follow(e); s.Enabled {
						b.supervise(e, s)
					}
				}
			}
		}
	}()
	return nil
}

type followPlan struct {
	gap          string
	verified     []string
	artifact     string
	version      uint32
	done         int
	action, wait string
}

func (s *FollowState) decide(turn string, p followPlan) bool {
	return s.decideAt(turn, p, time.Now())
}

func (s *FollowState) decideAt(turn string, p followPlan, now time.Time) bool {
	s.Verified, s.Artifact, s.Version = p.verified, p.artifact, p.version
	s.Next = p.action
	// Retry gaps independently of the agent turn budget. Re-reading the
	// checklist or receiving journal events cannot advance the retry clock.
	if p.gap == "" {
		s.EvidenceRetries, s.EvidenceDue = 0, 0
	} else if p.action == "" {
		s.State, s.Reason = "waiting", p.gap
		if now.Unix() >= s.EvidenceDue {
			if s.EvidenceRetries >= 3 {
				s.Enabled = false
				s.State = "paused"
				s.Next = "Check GitHub access, PR number and pushed revision, then resume"
				return false
			}
			s.EvidenceDue = now.Add(time.Minute << s.EvidenceRetries).Unix()
			s.EvidenceRetries++
		}
		s.RetryAt = s.EvidenceDue
		return false
	}
	if p.action == "" {
		if p.wait != "" {
			s.State, s.Reason = "waiting", p.wait
			s.RetryAt = now.Add(time.Minute).Unix()
		} else {
			s.State, s.Reason = "done", "Checklist complete · ordinary steps are self-reported"
			s.RetryAt = now.Add(time.Minute).Unix()
		}
		return false
	}
	if s.Turn == turn {
		s.Enabled = false
		s.State, s.Reason = "paused", "Previous continuation unconfirmed"
		return false
	}
	if s.Attempts > 0 && p.done <= s.Best {
		s.Stalls++
	} else {
		s.Best = p.done
		s.Stalls = 0
	}
	if s.Attempts >= 6 || s.Stalls >= 2 {
		s.Enabled = false
		s.State, s.Reason = "paused", "No checklist progress after two attempts"
		if s.Attempts >= 6 {
			s.Reason = "Six automatic turns reached"
		}
		return false
	}
	s.Attempts++
	s.Turn = turn
	s.State, s.Reason = "working", "Continuing authorized work"
	if p.wait != "" {
		s.Reason += " · " + p.wait
	}
	return true
}

func (b *Bench) supervise(e *Execution, old FollowState) {
	live, ok := e.Engine.(*engine.Engine)
	if !ok || e.Archived || e.Purpose != agent.Coding {
		return
	}
	obs := live.WakeEligibility()
	snap := live.Snapshot()
	if snap.Closed {
		return
	}
	if old.Observed == obs.Sequence && time.Now().Unix() < old.RetryAt {
		list := b.Artifacts.ChecklistFor(e.CollectionID, e.ID, conversationOf(e))
		if list.ID == old.Artifact && list.Version == old.Version {
			return
		}
	}
	s := old
	s.Observed = 0
	s.RetryAt = 0
	s.Next = ""
	s.Verified = nil
	s.State, s.Reason = "waiting", followWaitReason(obs.Reason)
	var wake bool
	switch {
	case e.RecoveryRequired || snap.Fault != "" || obs.Reason == "stopped":
		s.Enabled = false
		s.State, s.Reason = "paused", "Agent stopped or requires recovery"
	case !obs.Eligible:
		if snap.Busy {
			s.State, s.Reason = "working", "Agent is working"
		}
	case b.runningCommands(e.ID):
		s.Reason = "Waiting for commands"
	default:
		if mid, _ := b.PlannedPrincipal(e.ID); mid != "" {
			s.Enabled = false
			s.State, s.Reason = "paused", "Mission controls this conversation"
		} else {
			s.Observed = obs.Sequence
			p := b.assess(e, obs.Sequence)
			wake = s.decide(fmt.Sprintf("%s/%d", e.ID, obs.QuiescentSince.UnixNano()), p)
		}
	}
	f := &b.follow
	f.Lock()
	defer f.Unlock()
	id := conversationOf(e)
	if !reflect.DeepEqual(f.states[id], old) || b.Stopping() {
		return
	}
	if wake {
		list := b.Artifacts.ChecklistFor(e.CollectionID, e.ID, id)
		if s.Artifact != list.ID || s.Version != list.Version || b.runningCommands(e.ID) {
			return
		}
	}
	if err := f.save(id, s); err != nil || !wake {
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
	defer cancel()
	text := "[Lazybox] Continue only unfinished work authorized by the latest user request. Recheck current PR head and checks before any authorized repair. Leave manual steps, approvals and decisions to the person. Never merge, deploy or expand permissions on this reminder. Stop if the request is satisfied or withdrawn. " + b.checklistReminder(e)
	op := agent.Operation{Kind: agent.Message, ID: fmt.Sprintf("follow-%s-%d", e.ID, obs.Sequence), Text: text, Origin: &agent.Origin{Kind: "follow_through", Summary: "Continue until done"}}
	receipt, err := live.ApplyWake(ctx, op, obs.Sequence)
	if errors.Is(err, engine.ErrWakeChanged) {
		_ = f.save(id, old)
		return
	}
	if err != nil || receipt.Error != "" {
		s.Enabled = false
		s.State, s.Reason = "paused", "Continuation was not confirmed"
		_ = f.save(id, s)
		return
	}
	b.RecordPrompt(e, op.ID, text, work.PromptSource{Kind: work.SourceAgent})
}

func (b *Bench) runningCommands(id string) bool {
	for _, c := range b.Commands.List(id) {
		if !c.Done {
			return true
		}
	}
	return false
}

// Scan only until the latest owner message. Runner reminders do not make
// the checklist stale.
func currentList(e *Execution, n uint64, updated int64) bool {
	for n > 0 {
		start := n - min(n, 64)
		rows, err := e.spool.Range(start, n)
		if err != nil {
			return false
		}
		for i := len(rows) - 1; i >= 0; i-- {
			r := rows[i]
			if r.Time.UnixMilli() <= updated {
				return true
			}
			var ev struct {
				Type, Kind string
				Data       struct{ Origin *agent.Origin }
			}
			if json.Unmarshal(r.Value, &ev) != nil {
				return false
			}
			if ev.Type == "operation_accepted" && ev.Data.Origin == nil && (ev.Kind == "message" || ev.Kind == "steer") {
				return false
			}
		}
		n = start
	}
	return true
}

var followPR = regexp.MustCompile(`(?i)^(Merge|Checks pass on) ([\w.-]+/[\w.-]+)#([0-9]+)$`)

func (b *Bench) assess(e *Execution, n uint64) followPlan {
	list := b.Artifacts.ChecklistFor(e.CollectionID, e.ID, conversationOf(e))
	if list.ID == "" {
		return followPlan{wait: "No checklist for this request"}
	}
	doc, err := b.Artifacts.Get(e.CollectionID, list.ID, list.Version)
	var rows struct {
		Items []struct{ Text, Status string }
	}
	if err != nil || json.Unmarshal([]byte(doc.Content), &rows) != nil || len(rows.Items) == 0 {
		return followPlan{wait: "Checklist unavailable"}
	}
	if !currentList(e, n, doc.UpdatedAt) {
		return followPlan{artifact: list.ID, version: list.Version, wait: "Update the checklist for the latest request"}
	}
	p := followPlan{artifact: list.ID, version: list.Version}
	for _, row := range rows.Items {
		text := strings.TrimSpace(row.Text)
		switch {
		case strings.HasPrefix(strings.ToLower(text), "you:"):
			if row.Status == "done" {
				p.done++
			} else {
				p.wait = text
			}
		case followPR.MatchString(text):
			result := b.checkPull(e, followPR.FindStringSubmatch(text))
			if result.wait != "" {
				p.wait = result.wait + " · " + text
				if result.gap {
					p.gap = p.wait
				}
			} else if result.action != "" {
				p.action = result.action + " · " + text
			} else {
				p.verified = append(p.verified, text)
				p.done++
			}
		case row.Status == "done":
			p.done++
		case p.action == "":
			p.action = text
		}
	}
	if b.Delivery != nil {
		o, err := b.DeliveryOutcome(e)
		if err == nil {
			if o.Decision == "rejected" {
				p.wait = "Delivery rejected"
			} else if len(o.Candidates) == 0 || !o.Candidates[0].Current || o.Candidates[0].Verdict != "passed" {
				p.action = "Verify delivery on current revision"
			}
		} else if !errors.Is(err, ErrNoContract) {
			p.wait = "Delivery evidence unavailable"
		}
	}
	return p
}

type pullResult struct {
	action, wait string
	gap          bool
}

func (b *Bench) checkPull(e *Execution, m []string) pullResult {
	const missing = "PR status unavailable"
	repo, key := m[2], m[2]+"#"+m[3]
	w, err := b.Collections.Get(e.CollectionID)
	if err != nil {
		return pullResult{wait: missing, gap: true}
	}
	ctx, cancel := context.WithTimeout(b.ctx, 5*time.Second)
	defer cancel()
	var head, branch string
	for _, member := range w.Members {
		if member.Ready && strings.EqualFold(b.githubOrigin(ctx, member.Path), repo) {
			git := gitpublish.Git{}
			head, _ = git.Head(ctx, member.Path)
			branch, _ = git.Branch(ctx, member.Path)
			break
		}
	}
	if head == "" || branch == "" {
		return pullResult{wait: missing, gap: true}
	}
	for _, l := range b.WorkItems().Links(items.Filter{Workspace: e.CollectionID, Live: true}) {
		if l.Ref.Provider != "github" || !strings.EqualFold(l.Ref.Key, key) || l.Role == items.RoleMentions {
			continue
		}
		if _, reason := b.ItemTrackingStatus(e.CollectionID); reason != "" {
			return pullResult{wait: missing + " · " + reason, gap: true}
		}
		for _, tracked := range b.WorkItems().Tracked() {
			if tracked.Item.Ref == l.Ref {
				return trackedOutcome(tracked, head, branch, strings.EqualFold(m[1], "Merge"), time.Now())
			}
		}
		return pullResult{wait: missing, gap: true}
	}
	if _, err := b.LinkItemURL(e.ID, e.CollectionID, "https://github.com/"+repo+"/pull/"+m[3], items.RoleDelivers, items.SourceCLI); err != nil {
		return pullResult{wait: missing + " · " + err.Error(), gap: true}
	}
	return pullResult{wait: missing, gap: true}
}

func trackedOutcome(t items.TrackedItem, head, branch string, merge bool, now time.Time) pullResult {
	// Allow the scheduled poll to finish. A failed or missing read and a
	// different head still invalidate the evidence immediately.
	due, _ := items.Due(t, now.Add(-time.Minute), false)
	if !t.Known || due || t.Tracking.Failures > 0 || t.Tracking.LastError != "" {
		return pullResult{wait: "PR status unavailable", gap: true}
	}
	return pullOutcome(t.Item, head, branch, merge)
}

func pullOutcome(item items.Item, head, branch string, merge bool) pullResult {
	pr := item.PR
	if pr == nil || pr.HeadSHA == "" || pr.Head != branch || pr.HeadSHA != head {
		return pullResult{wait: "Waiting for current PR revision", gap: true}
	}
	if merge {
		if item.State == items.StateMerged {
			return pullResult{}
		}
		return pullResult{wait: "Merge requires your decision"}
	}
	switch pr.Checks {
	case "success":
		return pullResult{}
	case "pending":
		return pullResult{wait: "Checks running"}
	case "failure":
		if !items.Ended(item.State) {
			return pullResult{action: "Review failed checks"}
		}
		return pullResult{wait: "Checks failed on closed PR"}
	default:
		return pullResult{wait: "Check results incomplete", gap: true}
	}
}

func followWaitReason(reason string) string {
	switch reason {
	case "auth_required":
		return "Sign in to continue"
	case "exhausted":
		return "Account usage limit reached"
	case "active or unconfirmed child":
		return "Waiting for subagents"
	case "pending approval or question":
		return "Waiting for your response"
	case "queued message":
		return "Waiting for queued messages"
	default:
		return "Waiting for the current turn to finish"
	}
}
