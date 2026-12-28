package rotation

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// A switch closes the native process, and every sub-agent it runs (the Agent
// tool's in-process children) ends with it: a new subscription cannot inherit
// them. The rotation layer therefore keeps, from the events it relays, the
// sub-agents still running, so a switch the person asks for can be refused
// while they run, and the new session's checkpoint says which were stopped.

// subagentLimit bounds the sub-agents remembered at once; past it the one
// quiet longest is forgotten.
const subagentLimit = 64

// subagent is a running sub-agent as its events described it.
type subagent struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	// Step is its last reported step ("tool Bash", "responding").
	Step     string    `json:"step,omitempty"`
	Active   time.Time `json:"active"`
	Worktree string    `json:"worktree,omitempty"`
	Branch   string    `json:"branch,omitempty"`
	// Isolation is the isolation its spawning call asked for ("worktree"):
	// a provider reports the path only when the sub-agent finishes.
	Isolation  string `json:"isolation,omitempty"`
	Background bool   `json:"background,omitempty"`
	toolUse    string
}

// spawnCall is what a spawning tool call asked for, by tool-use id, until
// the sub-agent it started names it.
type spawnCall struct{ isolation, description string }

// live reports whether status leaves a sub-agent running in the native process.
func live(status agent.Status) bool {
	switch status {
	case agent.Starting, agent.Ready, agent.Running, agent.WaitingInput, agent.WaitingApproval:
		return true
	}
	return false
}

// track records what ev says of a sub-agent. root says the event is the
// main agent's; ev's ids carry their attempt. Holds s.mu.
func (s *session) track(ev agent.Event, root bool, now time.Time) {
	if ev.Type == "process_exit" || ev.Type == "session_closed" {
		// The process ended: nothing it ran is running.
		s.forgetSubagents()
		return
	}
	if ev.Type == "tool_activity" {
		s.trackSpawn(ev)
	}
	if root {
		return
	}
	if s.subagents == nil {
		s.subagents = map[string]*subagent{}
	}
	a, known := s.subagents[ev.AgentID]
	if ev.Type == "agent_status" {
		status := agent.Status(ev.Status)
		if ev.Status == "" && known {
			status = agent.Running // metadata only
		}
		if ev.Status == "" && !known {
			if slices.Contains(s.ended, ev.AgentID) {
				// Who it is, said after its run: nothing started.
				return
			}
			status = agent.Starting
		}
		if !live(status) {
			if known {
				delete(s.subagents, ev.AgentID)
				s.publish()
			}
			return
		}
		if !known {
			s.makeRoom()
			a = &subagent{ID: ev.AgentID}
			s.subagents[ev.AgentID] = a
		}
		if ev.Name != "" {
			a.Name = ev.Name
		}
		if ev.AgentKind != "" {
			a.Kind = ev.AgentKind
		}
		var data struct {
			Prompt         string `json:"prompt"`
			ToolUseID      string `json:"toolUseId"`
			Backgrounded   bool   `json:"backgrounded"`
			WorktreePath   string `json:"worktreePath"`
			WorktreeBranch string `json:"worktreeBranch"`
		}
		_ = json.Unmarshal(ev.Data, &data)
		if data.Prompt != "" {
			a.Prompt = data.Prompt
		}
		if data.Backgrounded {
			a.Background = true
		}
		if data.WorktreePath != "" {
			a.Worktree = data.WorktreePath
		}
		if data.WorktreeBranch != "" {
			a.Branch = data.WorktreeBranch
		}
		if data.ToolUseID != "" && a.toolUse == "" {
			a.toolUse = data.ToolUseID
			if call, ok := s.spawns[data.ToolUseID]; ok {
				a.Isolation = call.isolation
				if a.Name == "" {
					a.Name = call.description
				}
				delete(s.spawns, data.ToolUseID)
			}
		}
		a.Active = now
		s.publish()
		return
	}
	if !known {
		// Steps of a sub-agent no lifecycle event announced, or one that ended.
		return
	}
	a.Active = now
	switch ev.Type {
	case "activity":
		a.Step = ev.Status
		if ev.Status == "tool" && ev.Name != "" {
			a.Step = "tool " + ev.Name
		}
	case "message_delta":
		a.Step = "responding"
	case "question":
		a.Step = "waiting for an answer"
	case "approval":
		a.Step = "waiting for an approval"
	case "turn_ended":
		// A sub-agent's own turn is its whole run.
		delete(s.subagents, ev.AgentID)
		s.ended = append(s.ended, ev.AgentID)
		s.ended = s.ended[max(0, len(s.ended)-subagentLimit):]
		s.publish()
	}
}

// trackSpawn remembers what a spawning call (the Agent tool) asked for: its
// isolation names the worktree its sub-agent works in.
func (s *session) trackSpawn(ev agent.Event) {
	var call struct {
		Status string          `json:"status"`
		Type   string          `json:"type"`
		ID     string          `json:"id"`
		Name   string          `json:"name"`
		Input  json.RawMessage `json:"input"`
	}
	if json.Unmarshal(ev.Data, &call) != nil || call.Type != "tool_call" || call.ID == "" {
		return
	}
	if call.Status == "failed" {
		delete(s.spawns, call.ID)
		return
	}
	if call.Name != "Agent" && call.Name != "Task" {
		return
	}
	var input struct {
		Isolation   string `json:"isolation"`
		Description string `json:"description"`
	}
	if json.Unmarshal(call.Input, &input) != nil || (input.Isolation == "" && input.Description == "") {
		return
	}
	for _, a := range s.subagents {
		if a.toolUse == call.ID {
			// The sub-agent reported itself first.
			if a.Isolation == "" {
				a.Isolation = input.Isolation
				s.publish()
			}
			return
		}
	}
	if s.spawns == nil {
		s.spawns = map[string]spawnCall{}
	}
	if len(s.spawns) >= subagentLimit {
		clear(s.spawns)
	}
	s.spawns[call.ID] = spawnCall{isolation: input.Isolation, description: input.Description}
}

// makeRoom forgets the sub-agent quiet longest when the limit is reached.
func (s *session) makeRoom() {
	if len(s.subagents) < subagentLimit {
		return
	}
	var oldest *subagent
	for _, a := range s.subagents {
		if oldest == nil || a.Active.Before(oldest.Active) {
			oldest = a
		}
	}
	delete(s.subagents, oldest.ID)
}

// forgetSubagents drops every sub-agent: the native process that ran them is
// gone. Holds s.mu.
func (s *session) forgetSubagents() {
	if len(s.subagents) == 0 && len(s.spawns) == 0 {
		return
	}
	s.subagents, s.spawns, s.ended = nil, nil, nil
	s.publish()
}

// running lists the sub-agents still running, the most recently active first.
// Holds s.mu.
func (s *session) running() []subagent {
	out := make([]subagent, 0, len(s.subagents))
	for _, a := range s.subagents {
		out = append(out, *a)
	}
	slices.SortFunc(out, func(a, b subagent) int {
		if c := b.Active.Compare(a.Active); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// label names a sub-agent for a person.
func (a subagent) label() string {
	if a.Name != "" {
		return fmt.Sprintf("%q", a.Name)
	}
	return a.ID
}

// subagentsRunningError refuses a requested switch while sub-agents run.
func subagentsRunningError(agents []subagent) error {
	names := make([]string, 0, len(agents))
	for _, a := range agents {
		names = append(names, a.label())
	}
	noun := "sub-agent is"
	if len(agents) != 1 {
		noun = "sub-agents are"
	}
	return fmt.Errorf("%w: %d %s running (%s); switching subscription stops them. Switch when they finish, or switch now and stop them", agent.ErrSubagentsRunning, len(agents), noun, strings.Join(names, ", "))
}

// interruptedSection is the checkpoint's account of the sub-agents a switch
// stopped, or "" when none ran.
func interruptedSection(agents []subagent, now time.Time) string {
	if len(agents) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nINTERRUPTED SUB-AGENTS:\nThe subscription switch closed the previous native session, and these sub-agents, which it was still running, were STOPPED with it. They are not running now and will not report back. Their work may be partial: inspect their worktree, branch and files before relying on it. Restart one deliberately only if it is still needed.\n")
	for _, a := range agents {
		fmt.Fprintf(&b, "- id %s", a.ID)
		if a.Name != "" {
			fmt.Fprintf(&b, ", %q", a.Name)
		}
		if a.Kind != "" {
			fmt.Fprintf(&b, " (%s)", a.Kind)
		}
		if a.Background {
			b.WriteString(", background")
		}
		b.WriteString("\n")
		if !a.Active.IsZero() {
			fmt.Fprintf(&b, "  last activity: %s ago", now.Sub(a.Active).Round(time.Second))
			if a.Step != "" {
				fmt.Fprintf(&b, " (%s)", a.Step)
			}
			b.WriteString("\n")
		}
		switch {
		case a.Worktree != "" || a.Branch != "":
			fmt.Fprintf(&b, "  worktree: %s branch: %s\n", orUnknown(a.Worktree), orUnknown(a.Branch))
		case a.Isolation == "worktree":
			b.WriteString("  worktree: it ran in its own git worktree, whose path it had not reported; find it with `git worktree list`\n")
		}
		if prompt := summary(a.Prompt, 600); prompt != "" {
			fmt.Fprintf(&b, "  task: %s\n", prompt)
		}
	}
	return b.String()
}

func orUnknown(v string) string {
	if v == "" {
		return "(not reported)"
	}
	return v
}

// summary is text on one line, cut to limit bytes on a rune boundary.
func summary(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8Start(text[cut]) {
		cut--
	}
	return text[:cut] + "…"
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }
