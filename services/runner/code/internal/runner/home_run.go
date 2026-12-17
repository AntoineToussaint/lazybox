package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

// A command the agent hands back to the person (a login, a dev server, a
// manual test) runs from a "Run in <repo> home" button in a shell of the
// Terminal panel, in a repository's home checkout or the person's home
// folder. When it ends, the client reports it here and Lazybox tells the
// conversation, as a message Lazybox wrote: shown as an event, never as the
// person's words, and queued behind a turn in progress like any message.

// HomeRun is a finished home-run command, as the client reports it.
type HomeRun struct {
	// Operation is the client's report id: a retry delivers nothing new.
	Operation string
	Command   string
	// ExitCode is the shell's status, nil when it did not say.
	ExitCode *int32
	// Place is where it ran, in words: "api home", "your home folder".
	Place  string
	Output string
}

// ErrInvalidHomeRun refuses a report that lacks its id or command.
var ErrInvalidHomeRun = errors.New("invalid home-run report")

const (
	homeRunCommandMax = 4096
	homeRunPlaceMax   = 200
	// homeRunOutputMax bounds the output the agent is given: its last characters.
	homeRunOutputMax = 8000
)

// ReportHomeRun tells the conversation e that a home-run command ended.
// Delivery is "delivered", or "queued" behind a turn in progress.
func (b *Bench) ReportHomeRun(ctx context.Context, e *Execution, run HomeRun) (string, error) {
	command := strings.TrimSpace(run.Command)
	switch {
	case run.Operation == "" || len(run.Operation) > 100:
		return "", fmt.Errorf("%w: a report id is required (at most 100 bytes)", ErrInvalidHomeRun)
	case command == "":
		return "", fmt.Errorf("%w: the command is required", ErrInvalidHomeRun)
	case len(command) > homeRunCommandMax:
		return "", fmt.Errorf("%w: the command exceeds %d bytes", ErrInvalidHomeRun, homeRunCommandMax)
	}
	text, origin := homeRunMessage(command, run.ExitCode, oneLine(run.Place, homeRunPlaceMax), run.Output)
	text += "\n" + followThroughBriefing
	return b.deliverAgentMessage(ctx, e, "home-run-"+run.Operation, text, origin, work.PromptSource{Kind: work.SourceHomeRun})
}

// homeRunMessage is what the agent reads and the event the conversation shows.
func homeRunMessage(command string, exit *int32, place, output string) (string, agent.Origin) {
	where := place
	if where == "" {
		where = "the person's terminal"
	}
	verb, outcome, detail := "ended", "its exit status is unknown", ""
	if exit != nil {
		detail = fmt.Sprintf("exit %d", *exit)
		verb, outcome = "finished", "it succeeded (exit 0)"
		if *exit != 0 {
			verb, outcome = "failed", fmt.Sprintf("it failed (exit %d)", *exit)
		}
	}
	var body strings.Builder
	fmt.Fprintf(&body, "[Lazybox] The person ran a command you handed them, in %s, and it ended: %s. Lazybox wrote this, not the person.\n\n", where, outcome)
	fence := "```"
	for strings.Contains(command, fence) {
		fence += "`"
	}
	fmt.Fprintf(&body, "%ssh\n%s\n%s\n", fence, command, fence)
	if output = strings.TrimSpace(output); output != "" {
		if r := []rune(output); len(r) > homeRunOutputMax {
			output = "…" + string(r[len(r)-homeRunOutputMax+1:])
		}
		body.WriteString("\n" + output + "\n")
	}
	body.WriteString("\nUse the person's latest instructions to decide whether this result still matters.")
	if exit != nil && *exit != 0 {
		body.WriteString(" If it blocks the requested outcome, diagnose the failure from what you can see; if progress requires the person's help again, explain the specific blocker and what to run.")
	} else {
		body.WriteString(" If work remains, take the next authorized step and verify the requested outcome.")
	}
	summary := fmt.Sprintf("`%s` %s", oneLine(command, 120), verb)
	if place != "" {
		summary += " in " + place
	}
	return body.String(), agent.Origin{Kind: agent.OriginHomeRunFinished, Summary: summary, Detail: detail}
}
