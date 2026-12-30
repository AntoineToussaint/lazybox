package runner

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/preferences"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/sessionstore"
)

// Never pass journal text, IDs, command lines or repository names to the
// destination. Each archive adds one version to the Runner's local report.
func (b *Bench) startWorkspaceFeedback(workspace string) {
	if b.Preferences == nil || b.Collections == nil || b.Artifacts == nil || b.History == nil || workspace == "" {
		return
	}
	dev := b.Preferences.Snapshot().Developer
	if !dev.Enabled(preferences.Feedback) || dev.Workspace == workspace {
		return
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.watchers.Add(1)
	b.mu.Unlock()
	go func() {
		defer b.watchers.Done()
		if err := b.workspaceFeedback(workspace, dev.Workspace); err != nil && b.ctx.Err() == nil {
			log.Printf("workspace feedback: %v", err)
		}
	}()
}

func (b *Bench) workspaceFeedback(workspace, destination string) error {
	source, err := b.Collections.Get(workspace)
	if err != nil {
		return err
	}
	if source.State != "archived" || source.ArchiveReceipt == "" {
		return nil
	}
	heads, err := b.History.Query(b.ctx, sessionstore.Query{Workspace: &workspace, Limit: 100})
	if err != nil {
		return err
	}
	var conversations, approvals, questions, failures, interrupts, partial int
	for _, h := range heads {
		if b.ctx.Err() != nil {
			return b.ctx.Err()
		}
		if agent.IsAssistant(h.Purpose) {
			continue
		}
		timeline, err := b.OpenTimeline(h.ID)
		if err != nil {
			partial++
			continue
		}
		records, start, _, err := timeline.Page(0, 0, 128<<10)
		if err != nil {
			partial++
			continue
		}
		if start > 1 {
			partial++
		}
		conversations++
		for _, r := range records {
			var event struct{ Type, Status string }
			if json.Unmarshal(r.Value, &event) != nil {
				continue
			}
			switch event.Type {
			case "approval":
				approvals++
			case "question":
				questions++
			case "failure":
				failures++
			case "turn_ended":
				switch event.Status {
				case "interrupted", "cancelled", "canceled", "stopped":
					interrupts++
				}
			}
		}
	}
	// Check again after reading. Never redirect a queued report to a new destination.
	dev := b.Preferences.Snapshot().Developer
	if !dev.Enabled(preferences.Feedback) || dev.Workspace != destination || workspace == destination {
		return nil
	}
	ws, err := b.Collections.Get(destination)
	if err != nil {
		return err
	}
	if ws.State != "ready" {
		return nil
	}
	content := fmt.Sprintf("## Workspace feedback\n\nOne archived workspace per version. Use History to compare archives. Counts are signals for investigation, not confirmed product defects.\n\n| Signal | Events |\n|---|---:|\n| Approval requests | %d |\n| Questions | %d |\n| Failure events | %d |\n| Interrupted turns | %d |\n\nReviewed the latest 128 KiB per conversation from up to 100 recent entries. Read %d conversations. Partial or unavailable histories numbered %d.", approvals, questions, failures, interrupts, conversations, partial)
	_, err = b.Artifacts.PublishReview(destination, "lazybox-workspace-feedback", "Workspace feedback", content, "", artifacts.Source{Kind: "agent", TurnID: source.ArchiveReceipt})
	return err
}
