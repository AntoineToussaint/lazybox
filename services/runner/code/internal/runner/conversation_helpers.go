package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/telemetry"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

func (b *Bench) agentTitle(ctx context.Context, e *Execution) string {
	if record, err := b.History.Get(ctx, e.ID); err == nil && record.DisplayTitle != "" {
		return record.DisplayTitle
	}
	return firstOf(e.Saved.DisplayTitle, e.Engine.Snapshot().Title, e.Saved.Title, "Orchestrator")
}

// childWorkspace creates a workspace with the parent workspace's
// repositories, each on a new branch started from the parent's branch.
func (b *Bench) childWorkspace(ctx context.Context, parent, title, key, startFrom string) (string, error) {
	c, err := b.Collections.Get(parent)
	if err != nil {
		return "", err
	}
	spec := collections.Spec{Name: truncateRunes(title, 120)}
	startFrom = strings.TrimSpace(startFrom)
	for _, m := range c.Members {
		if !m.Ready || m.RepositoryID == "" {
			continue
		}
		base := firstOf(m.Branch, m.BaseRef)
		if startFrom != "" {
			// A branch of origin chosen to start from, fetched first (start_from.go).
			if base, _, err = b.refreshStart(ctx, "", m.RepositoryID, m.Name, startFrom, func(string, string) error { return nil }); err != nil {
				return "", fmt.Errorf("%w: %v", work.ErrRefused, err)
			}
		}
		spec.Members = append(spec.Members, collections.MemberSpec{Name: m.Name, RepositoryID: m.RepositoryID, BaseRef: base})
	}
	if len(spec.Members) == 0 {
		return "", fmt.Errorf("%w: the workspace has no repository to branch from", work.ErrRefused)
	}
	return b.createChildWorkspace(ctx, spec, key)
}

func (b *Bench) createChildWorkspace(ctx context.Context, spec collections.Spec, key string) (string, error) {
	created, err := b.Collections.Create(ctx, truncateRunes("agent/"+key, 128), spec)
	if err != nil {
		return "", err
	}
	_ = b.WorkspaceCreated(ctx, created.ID, nil, nil)
	return created.ID, nil
}

func truncateRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// deliverAgentMessage queues a message in a conversation as a turn,
// labelled with its origin, and keeps it in the prompt log.
func (b *Bench) deliverAgentMessage(ctx context.Context, e *Execution, operation, text string, origin agent.Origin, source work.PromptSource) (string, error) {
	e, err := b.latest(e)
	if err != nil {
		return "", err
	}
	s := e.Engine.Snapshot()
	if s.Closed {
		return "", errors.New("the conversation has ended")
	}
	delivery := "delivered"
	if s.Busy || s.Queued > 0 || len(s.Pending) > 0 {
		delivery = "queued"
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	receipt, err := e.Engine.Apply(ctx, agent.Operation{ID: operation, Kind: agent.Message, Text: text, Origin: &origin})
	if err != nil {
		return "", err
	}
	if receipt.Error != "" {
		return "", errors.New(receipt.Error)
	}
	b.RecordPrompt(e, operation, text, source)
	return delivery, nil
}

// recordLineageEvent is one quiet, structured line in a conversation.
func (b *Bench) recordLineageEvent(e *Execution, kind, text string, data map[string]any) {
	if e == nil {
		return
	}
	head, err := b.latest(e)
	if err != nil || head.Archived || head.Engine.Snapshot().Closed {
		return
	}
	raw, _ := json.Marshal(data)
	_ = b.Record(head, agent.Event{Type: kind, Text: text, Data: raw})
}

// LineageOf is a conversation's place in a tree, or false when it has none.
func (b *Bench) LineageOf(e *Execution, title string) (SessionLineage, bool) {
	if b.Reviews != nil {
		runs := b.Reviews.RunsOf(e.ID, conversationOf(e))
		for _, review := range runs {
			if review.Role != reviews.RoleReviewer {
				continue
			}
			parent := review.Run.SourceConversation
			if parent == "" {
				parent = review.Run.SourceSession
			}
			return SessionLineage{Parent: parent, ParentTitle: review.Run.SourceTitle, Role: "reviewer"}, true
		}
		// Older clients render only one generation of review lineage.
		// Leave authors at the top so their native reviewers stay reachable.
		if len(runs) > 0 {
			return SessionLineage{}, false
		}
	}
	// A title opts into placement only. Resolve the real starter from the
	// original receipt, never a follow-up or a similarly named conversation.
	topic, marked := strings.CutPrefix(title, "Review · ")
	starts := b.conversationStarts
	if marked && strings.TrimSpace(topic) != "" && starts != nil && e.CollectionID != "" {
		if parent, ok := starts.parents.Load(peerLocation{e.CollectionID, conversationOf(e)}); ok {
			return SessionLineage{Parent: parent.(string), Role: "review-peer"}, true
		}
	}
	return SessionLineage{}, false
}

func oneLine(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); limit > 0 && len(r) > limit {
		text = string(r[:limit-1]) + "…"
	}
	return text
}

func (b *Bench) planBaseline(ctx context.Context, workspace string) ([]work.BaselineMember, error) {
	if workspace == "" || b.Collections == nil {
		return nil, fmt.Errorf("%w: a pinned plan requires a workspace", work.ErrRefused)
	}
	c, err := b.Collections.Get(workspace)
	if err != nil {
		return nil, err
	}
	evidence, err := b.Collections.Evidence(ctx, workspace)
	if err != nil {
		return nil, err
	}
	if len(c.Members) == 0 || len(evidence) != len(c.Members) {
		return nil, fmt.Errorf("%w: workspace membership is empty or changed while capturing the baseline", work.ErrRefused)
	}
	var baseline []work.BaselineMember
	for i, m := range c.Members {
		e := evidence[i]
		if !m.Ready || e.Path != m.Path || e.Name != m.Name || e.Head == "" || e.Error != "" || e.Status != "" {
			return nil, fmt.Errorf("%w: member %q must be ready, clean and readable before proposing a pinned plan", work.ErrRefused, m.Name)
		}
		baseline = append(baseline, work.BaselineMember{Name: m.Name, Repository: m.RepositoryID, Commit: e.Head})
	}
	return baseline, nil
}

func (b *Bench) conversationCost(ctx context.Context, conversation string, since, until time.Time, fresh bool) (float64, error) {
	if b.Telemetry == nil || conversation == "" {
		return 0, errors.New("usage is unavailable")
	}
	key := costWindow{conversation, since, until}
	if v, ok := b.conversationCosts.Load(key); !fresh && ok && time.Since(v.(cachedCost).at) < 5*time.Second {
		return v.(cachedCost).usd, nil
	}
	var prices telemetry.Pricer
	if b.Preferences != nil {
		prices = b.Preferences.Rates()
	}
	report, err := b.Telemetry.Report(ctx, telemetry.Query{Conversation: conversation, Prices: prices, Since: since, Until: until})
	if err != nil {
		return 0, err
	}
	var nanos int64
	for _, g := range report.Groups {
		if g.Nanos != nil {
			nanos += *g.Nanos
		}
	}
	usd := float64(nanos) / 1e9
	b.conversationCosts.Store(key, cachedCost{at: time.Now(), usd: usd})
	return usd, nil
}

type costWindow struct {
	conversation string
	since, until time.Time
}

type cachedCost struct {
	at  time.Time
	usd float64
}

// SessionLineage is where a conversation sits under another, for the app's
// Agents list and header: today only a reviewer under the conversation it
// reviews. Peer conversations record their origin as lineage events instead.
type SessionLineage struct {
	Parent, ParentTitle, Role string
}
