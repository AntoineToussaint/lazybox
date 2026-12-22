package runner

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/engine"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
)

// End only resumable coding sessions with positive completion evidence.
// A quiet agent may still be waiting for checks, decisions or another turn.
const finishedGrace = 30 * time.Minute

func (b *Bench) watchFinished() {
	b.watchers.Add(1)
	go func() {
		defer b.watchers.Done()
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-b.ctx.Done():
				return
			case now := <-tick.C:
				for _, e := range b.List() {
					if b.Stopping() {
						return
					}
					b.releaseFinished(e, now)
				}
			}
		}
	}()
}

func (b *Bench) releaseFinished(e *Execution, now time.Time) {
	if e.Purpose != agent.Coding || e.CollectionID == "" || e.Archived || e.RecoveryRequired || b.Follow(e).Enabled {
		return
	}
	live, ok := e.Engine.(*engine.Engine)
	if !ok {
		return
	}
	s := live.Snapshot()
	if s.Closed || s.Fault != "" || s.Busy || s.Reference == "" || !s.Capabilities.Resume || now.Sub(s.Agents["root"].TurnEndedAt) < finishedGrace {
		return
	}
	obs := live.WakeEligibility()
	if !obs.Eligible || obs.LastEvent.IsZero() || now.Sub(obs.LastEvent) < finishedGrace || now.Sub(obs.QuiescentSince) < finishedGrace {
		return
	}
	if _, _, err := b.successorSource(b.ctx, e); err != nil {
		return
	}
	id := conversationOf(e)
	list := b.Artifacts.ChecklistFor(e.CollectionID, e.ID, id)
	if list.ID == "" {
		return
	}
	doc, err := b.Artifacts.Get(e.CollectionID, list.ID, list.Version)
	var rows struct {
		Items []struct{ Text, Status string }
	}
	if err != nil || json.Unmarshal([]byte(doc.Content), &rows) != nil || len(rows.Items) == 0 || !currentList(e, obs.Sequence, doc.UpdatedAt) {
		return
	}
	for _, row := range rows.Items {
		// PR rows need live evidence. Never initiate tracking to reclaim memory.
		if row.Status != "done" || followPR.MatchString(strings.TrimSpace(row.Text)) {
			return
		}
	}
	if b.Delivery != nil {
		if _, bound := b.Delivery.Binding(id); bound {
			return
		}
	}
	for _, m := range b.Reviews.RunsOf(e.ID, id) {
		if m.Run.InProgress() || m.Run.PendingSummary != "" || pendingReviewWork(m.Run) {
			return
		}
	}
	if latest := b.Artifacts.ChecklistFor(e.CollectionID, e.ID, id); latest.ID != list.ID || latest.Version != list.Version {
		return
	}
	b.closeFinished(e, obs.Sequence, false)
}

// closeFinished never cancels commands. Serialize with command startup,
// resumption and the decision to enable follow-through.
func (b *Bench) closeFinished(e *Execution, seq uint64, archive bool) {
	live, ok := e.Engine.(*engine.Engine)
	if !ok || e.Archived || e.RecoveryRequired || !e.Continuation.TryLock() {
		return
	}
	defer e.Continuation.Unlock()
	if !e.activity.TryLock() {
		return
	}
	defer e.activity.Unlock()
	if b.Stopping() {
		return
	}
	for _, c := range b.Commands.List(e.ID) {
		if !c.Done || c.CleanupUnconfirmed() {
			return
		}
	}
	if !archive {
		if store := b.workItems.store; store != nil {
			for _, link := range store.Links(items.Filter{Workspace: e.CollectionID, Live: true}) {
				for _, t := range link.Triggers {
					if t.Active && needsTurn(t.Action) && t.Conversation == conversationOf(e) {
						return
					}
				}
			}
		}
		if !b.follow.TryLock() {
			return
		}
		defer b.follow.Unlock()
		if b.follow.states[conversationOf(e)].Enabled {
			return
		}
	}
	closed, err := live.CloseIfIdle(seq)
	if err != nil {
		log.Printf("end finished agent %s: %v", e.ID, err)
		return
	}
	if closed && archive {
		if err := b.History.Archive(b.ctx, e.ID, true); err != nil {
			log.Printf("archive completed reviewer %s: %v", e.ID, err)
		}
	}
}

func pendingReviewWork(r reviews.Run) bool {
	if r.Paused || r.StopReason == reviews.StopError || r.TemplateID == reviews.ReviewPRCITemplate && !r.PRHandoffSent {
		return true
	}
	for _, q := range r.Asks {
		if q.State == reviews.AskPending || q.State == reviews.AskAnswered && !q.Told {
			return true
		}
	}
	return false
}

// A handoff counts only once its author's own turn succeeded. Never use
// an unrelated turn (or merely sending the findings) as acknowledgement.
func handledReview(r reviews.Run, operation string) bool {
	return operation == "review-summary-"+r.ID || operation == "review-pr-ci-"+r.ID ||
		operation == fmt.Sprintf("review-%s-findings-%d", strings.TrimPrefix(r.ID, "rv-"), r.Round)
}

func (b *Bench) closeHandledReviewers(author *Execution, matches []reviews.Match, ended bool) {
	if b.Stopping() {
		return
	}
	s := author.Engine.Snapshot()
	if !ended && (s.Busy || s.Fault != "" || s.Agents["root"].Status != agent.Done) {
		return
	}
	for _, m := range matches {
		if m.Role != reviews.RoleAuthor || (!ended && !handledReview(m.Run, s.LastTurnOperation)) {
			continue
		}
		rv, err := b.Reviews.Load(m.Workspace)
		if err != nil {
			continue
		}
		for _, r := range rv.Runs {
			if r.ID != m.Run.ID || r.State != reviews.RunDone || r.Active() || r.PendingSummary != "" || pendingReviewWork(r) {
				continue
			}
			if !ended && !handledReview(r, s.LastTurnOperation) {
				continue
			}
			left := false
			for _, c := range rv.Comments {
				if c.ReviewID == r.ID && c.Live() && (c.Disposition != reviews.Sent || c.SentTo != author.ID) {
					left = true
					break
				}
			}
			if left {
				continue
			}
			e, err := b.Get(r.ReviewerSession)
			if err != nil || e.Purpose != agent.Reviewer || e.ID == author.ID {
				continue
			}
			live, ok := e.Engine.(*engine.Engine)
			if !ok {
				continue
			}
			obs := live.WakeEligibility()
			if !obs.Eligible || (!ended && obs.QuiescentSince.After(s.Agents["root"].TurnEndedAt)) {
				continue
			}
			b.closeFinished(e, obs.Sequence, true)
		}
	}
}

// CloseAuthorReviewers releases settled reviews when the person explicitly
// ends their main conversation, including reviews without an automatic handoff.
func (b *Bench) CloseAuthorReviewers(e *Execution) {
	if b.Reviews == nil || !e.Engine.Snapshot().Closed {
		return
	}
	if latest, err := b.latest(e); err == nil && latest.ID == e.ID {
		b.closeHandledReviewers(e, b.Reviews.RunsOf(e.ID, conversationOf(e)), true)
	}
}
