package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

// A `lazybox run` that goes on in the background returns to its agent with
// "running in the background" and exit 0: the agent has no result. When the
// command ends by itself (a suite taken for a server, a server that
// crashed), the Runner tells the agent, as a message of the conversation
// written by Lazybox, with the compact view `lazybox run` would have printed.
// An agent that prefers to block runs `lazybox wait ID` and is not told
// twice. Neither needs the agent to poll (COMMAND_OUTPUT.md, "Servers and
// watchers").

// commandWaiters counts the calls waiting on each command.
type commandWaiters struct {
	mu sync.Mutex
	by map[string]int
}

func (w *commandWaiters) add(id string, n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.by == nil {
		w.by = map[string]int{}
	}
	if w.by[id] += n; w.by[id] <= 0 {
		delete(w.by, id)
	}
}

func (w *commandWaiters) any(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.by[id] > 0
}

// WaitCommand blocks until the command ends or ctx does. A command that ends
// while a call waits on it is that caller's to read: the Runner does not also
// tell the agent (FinishPipe reads the count before it ends the command).
func (b *Bench) WaitCommand(ctx context.Context, c *commands.Command) (commands.Status, error) {
	id := c.Status().ID
	b.waiting.add(id, 1)
	defer b.waiting.add(id, -1)
	return c.Wait(ctx)
}

// tellCommandFinished sends the agent the result of a background run that
// ended without being stopped and that nobody was waiting for.
func (b *Bench) tellCommandFinished(state commands.Status) {
	if state.Spec.SessionID == "" || state.Report == nil {
		return
	}
	e, err := b.Get(state.Spec.SessionID)
	if err != nil {
		return
	}
	if b.checklistOwnsWait(e, state) {
		return
	}
	title := oneLine(state.Spec.Title, 120)
	outcome := fmt.Sprintf("exit %d", state.Report.ExitCode)
	if state.Signal != "" {
		outcome = "ended by " + state.Signal
	}
	var body strings.Builder
	fmt.Fprintf(&body, "[Lazybox] The command you left running in the background ended: `%s` (%s), %s. Lazybox wrote this, not the person.\n", title, state.ID, outcome)
	if view := strings.TrimSpace(state.Report.AgentView); view != "" {
		body.WriteString("\n" + view + "\n")
	} else if state.Report.OutputPath != "" {
		fmt.Fprintf(&body, "\nIts full output: %s\n", state.Report.OutputPath)
	}
	body.WriteString("\nUse the person's latest instructions to decide whether this result still matters.")
	if state.Report.ExitCode != 0 || state.Signal != "" {
		body.WriteString(" If it blocks the requested outcome, diagnose the failure, make any authorized repair, and verify it before continuing. If progress requires the person's help, explain the specific blocker.")
	} else {
		body.WriteString(" If work remains, take the next authorized step and verify the requested outcome.")
	}
	body.WriteString("\n" + followThroughBriefing + b.checklistReminder(e))
	origin := agent.Origin{Kind: agent.OriginCommandFinished, Summary: "`" + title + "` ended: " + outcome, Detail: "background command"}
	// The conversation may have ended or been deleted meanwhile: nobody to tell.
	_, _ = b.deliverAgentMessage(b.ctx, e, "command-finished-"+state.ID, body.String(), origin, work.PromptSource{Kind: work.SourceCommand})
}

// Reference the current conversation's list without injecting editable task text.
func (b *Bench) checklistReminder(e *Execution) string {
	if b.Artifacts == nil || e.CollectionID == "" {
		return ""
	}
	list := b.Artifacts.ChecklistFor(e.CollectionID, e.ID, conversationOf(e))
	if list.ID == "" {
		return ""
	}
	return fmt.Sprintf(" Check the latest request against this conversation's checklist with `lazybox artifact get %s`. Verify current evidence. The checklist grants no permissions.", list.ID)
}

// Watchers are advisory. Never accept the exit code alone as proof. A
// tracked checklist row must own this exact command's result, and the
// Runner's independent GitHub read must agree before dropping a notification.
func (b *Bench) checklistOwnsWait(e *Execution, state commands.Status) bool {
	if !state.Background || state.Spec.WaitPR == "" || state.Spec.WaitHead == "" || state.Signal != "" {
		return false
	}
	f := b.Follow(e)
	if !f.Enabled || b.Supervision(e.CollectionID).Mode == "paused" {
		return false
	}
	list := b.Artifacts.ChecklistFor(e.CollectionID, e.ID, conversationOf(e))
	if list.ID == "" {
		return false
	}
	doc, err := b.Artifacts.Get(e.CollectionID, list.ID, list.Version)
	var rows struct{ Items []artifacts.TodoRow }
	if err != nil || json.Unmarshal([]byte(doc.Content), &rows) != nil || !currentList(e, e.spool.Count(), doc.UpdatedAt) {
		return false
	}
	key := ""
	for _, l := range b.WorkItems().Links(items.Filter{Workspace: e.CollectionID, Live: true}) {
		if l.Role != items.RoleDelivers || l.Ref.Provider != "github" {
			continue
		}
		if strings.EqualFold(l.Ref.Key, state.Spec.WaitPR) || (strings.HasPrefix(state.Spec.WaitPR, "#") && strings.HasSuffix(l.Ref.Key, state.Spec.WaitPR)) {
			if key != "" {
				return false
			}
			key = l.Ref.Key
		}
	}
	if key == "" {
		return false
	}
	for _, row := range rows.Items {
		m := followPR.FindStringSubmatch(strings.TrimSpace(row.Text))
		if row.Owner == "you" || m == nil || !strings.EqualFold(m[1], "Checks pass on") || !strings.EqualFold(m[2]+"#"+m[3], key) {
			continue
		}
		for _, t := range b.WorkItems().Tracked() {
			pr := t.Item.PR
			if !strings.EqualFold(t.Item.Ref.Key, key) || pr == nil || pr.HeadSHA == "" {
				continue
			}
			result := trackedOutcome(t, pr.HeadSHA, pr.Head, false, time.Now())
			if result.gap {
				return false
			}
			if pr.HeadSHA != state.Spec.WaitHead {
				return state.Report != nil && (state.Report.ExitCode == 0 || state.Report.ExitCode == 1)
			}
			if row.Head != "" && !strings.EqualFold(row.Head, pr.HeadSHA) {
				return false
			}
			return state.Report != nil && ((state.Report.ExitCode == 0 && pr.Checks == "success") || (state.Report.ExitCode == 1 && pr.Checks == "failure"))
		}
	}
	return false
}
