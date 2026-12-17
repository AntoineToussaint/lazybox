package runner

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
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
	items, err := b.Artifacts.List(e.CollectionID)
	if err != nil {
		return ""
	}
	conversation := conversationOf(e)
	for _, item := range items {
		if item.Kind == "todo-list" && item.Title == "Definition of done" && (item.OriginSessionID == e.ID || (conversation != "" && item.OriginConversationID == conversation)) {
			return fmt.Sprintf(" Check the latest request against this conversation's checklist with `lazybox artifact get %s`. Verify current evidence. The checklist grants no permissions.", item.ID)
		}
	}
	return ""
}
