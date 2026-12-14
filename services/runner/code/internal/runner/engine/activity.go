package engine

import (
	"encoding/json"
	"regexp"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

func (e *Engine) observe(ev agent.Event) {
	id := ev.AgentID
	if id == "" {
		id = "root"
	}
	a, exists := e.state.Agents[id]
	// A worker from before the fix (agents outlive the Runner) may still
	// announce a backgrounded command's call as a forked run: not an agent.
	if !exists && ev.Type == "agent_status" && agent.PhantomShellFork(id, ev.AgentKind, ev.NativeID) {
		return
	}
	if !exists {
		switch ev.Type {
		case "agent_status", "turn_started", "turn_ended", "question", "approval", "failure":
		default:
			return
		}
		if len(e.state.Agents) >= activityLimit {
			e.state.ActivityTruncated = true
			if !e.forgetFinished() {
				return
			}
		}
		a = agent.Activity{ID: id, Name: "Agent", Kind: "agent", Status: agent.Unknown}
		if id != "root" {
			a.ParentID = ev.ParentAgentID
			if a.ParentID == "" {
				a.ParentID = "root"
			}
		}
	}
	// Tool activity names the current step, independently of the agent’s name.
	if ev.Name != "" && ev.Type != "activity" {
		a.Name = ev.Name
	}
	if ev.AgentKind != "" {
		a.Kind = ev.AgentKind
	}
	if ev.NativeID != "" {
		a.NativeID = ev.NativeID
	}
	if ev.ParentAgentID != "" && id != "root" && ev.ParentAgentID != id {
		a.ParentID = ev.ParentAgentID
	}
	now := time.Now().UTC()
	// phase moves PhaseSince only on a change, so a client can say how long
	// the agent has been on this step ("Running Bash · 12s").
	phase := func(name, tool string) {
		if a.Phase != name || a.Tool != tool {
			a.Phase, a.Tool, a.PhaseSince = name, tool, now
		}
	}
	switch ev.Type {
	case "session_ready":
		a.Status = agent.Ready
	case "turn_started":
		a.Status = agent.Running
		a.TurnStartedAt = now
		phase("working", "")
	case "turn_ended":
		a.Status, a.LastTurnStatus = agent.TurnStatus(ev.Status), ev.Status
		a.TurnEndedAt = now
		phase("", "")
	case "question":
		a.Status = agent.WaitingInput
		phase("", "")
	case "approval":
		a.Status = agent.WaitingApproval
		phase("", "")
	case "request_resolved":
		a.Status = agent.Running
		phase("working", "")
	case "activity":
		if a.Status != agent.Stopped {
			tool := ""
			if ev.Status == "tool" {
				tool = ev.Name
			}
			phase(ev.Status, tool)
		}
	case "message_delta":
		if a.Phase != "" {
			phase("responding", "")
		}
	case "tool_activity":
		e.touch(id, ev, now)
	case "agent_status":
		switch agent.Status(ev.Status) {
		case "":
			// Metadata can arrive independently of the lifecycle.
			if !exists {
				a.Status = agent.Starting
			}
		case agent.Starting, agent.Ready, agent.Running, agent.WaitingInput, agent.WaitingApproval, agent.Done, agent.Interrupted, agent.Failed, agent.Stopped, agent.Unknown:
			if ev.Status != "ready" || (a.Status != agent.Done && a.Status != agent.Interrupted) {
				a.Status = agent.Status(ev.Status)
			}
		default:
			a.Status = agent.Unknown
		}
		foldReported(&a, ev)
	case "profile_switching":
		for id, child := range e.state.Agents {
			if id != "root" && !stoppedStatus(child.Status) {
				child.Status = agent.Stopped
				e.state.Agents[id] = child
			}
		}
		a.Status = agent.Switching
	case "profile_changed":
		if id == "root" {
			e.state.Profile = ev.Text
			e.state.Reference = ev.SessionID
			e.state.Fault = ""
			e.state.Account = &agent.AccountObservation{State: "unknown"}
			a.Status = agent.Starting
			if ev.Status == "checkpoint_next_message" {
				// Nothing runs until the person's next message.
				a.Status = agent.Ready
				phase("", "")
			}
		}
	case "failure":
		a.Status = agent.Failed
		phase("", "")
	case "process_exit":
		for id, child := range e.state.Agents {
			if child.Status == agent.Running || child.Status == agent.Starting || child.Status == agent.WaitingInput || child.Status == agent.WaitingApproval {
				child.Status = agent.Unknown
				child.Phase, child.Tool = "", ""
				e.state.Agents[id] = child
			}
		}
		a.Status = agent.Unknown
		phase("", "")
	case "session_closed":
		for id, child := range e.state.Agents {
			if id != "root" && stoppedStatus(child.Status) {
				continue
			}
			child.Status = agent.Stopped
			child.UpdatedAt = now
			child.Phase, child.Tool = "", ""
			e.state.Agents[id] = child
		}
		a.Status = agent.Stopped
		phase("", "")
	}
	a.UpdatedAt = now
	e.state.Agents[id] = a
	// While a conversation is stopped at one model's limit, only its own named
	// limit replaces that: usage reports and vaguer errors do not say why it
	// stopped. A switch or another model clears it.
	held := e.state.Fault == "exhausted" && e.state.Account != nil && e.state.Account.ModelLimit() != "" &&
		(ev.Type != "failure" || id != "root" || ev.Account == nil || ev.Account.ResetAt == 0)
	if ev.Account != nil && !held && (ev.Account.State != "unknown" || e.state.Account == nil || e.state.Account.State == "unknown") {
		observation := *ev.Account
		e.state.Account = &observation
	}
}

// activityLimit bounds the agents a session's activity tree keeps.
const activityLimit = 256

// forgetFinished makes room for a new sub-agent past activityLimit: the
// sub-agent that ended longest ago leaves. One still at work never does, nor
// the main agent. A bound that kept the first sub-agents for good would leave
// every later one, in a conversation used all day, unknown to the Runner:
// impossible to stop and absent from the session's status.
//
// A sub-agent the Runner only lost track of (Unknown, after its process
// exited) may still be reported again by an adopted host, so it leaves only
// when no sub-agent has truly ended.
func (e *Engine) forgetFinished() bool {
	for _, lost := range []bool{false, true} {
		oldest := ""
		for id, a := range e.state.Agents {
			if id == "root" || liveStatus(a.Status) || (a.Status == agent.Unknown) != lost {
				continue
			}
			if oldest == "" || a.UpdatedAt.Before(e.state.Agents[oldest].UpdatedAt) || (a.UpdatedAt.Equal(e.state.Agents[oldest].UpdatedAt) && id < oldest) {
				oldest = id
			}
		}
		if oldest != "" {
			delete(e.state.Agents, oldest)
			return true
		}
	}
	return false
}

func liveStatus(s agent.Status) bool {
	return s == agent.Running || s == agent.Starting || s == agent.WaitingInput || s == agent.WaitingApproval
}

// lastMessageLimit bounds the retained tail of the main agent's latest message.
const lastMessageLimit = 512

// recordMessage keeps the tail of the main agent's latest message, so a list
// of conversations can say what each one last said without reading its
// transcript. Message boundaries match the transcript's: a turn, a request or
// a tool call between deltas starts a new message.
func (e *Engine) recordMessage(ev agent.Event) {
	if ev.AgentID != "" && ev.AgentID != "root" {
		return
	}
	switch ev.Type {
	case "message_delta":
		if ev.Text == "" {
			return
		}
		text := ev.Text
		if e.messageOpen {
			text = e.state.LastMessage + text
		}
		e.state.LastMessage, e.messageOpen = tail(text, lastMessageLimit), true
	case "turn_started", "turn_ended", "session_closed", "approval", "question", "request_resolved":
		e.messageOpen = false
	case "activity":
		if ev.Status == "tool" {
			e.messageOpen = false
		}
	}
}

// Bounds of the quoted excerpts an Activity keeps. The adapters journal the
// provider's own bound (8000 runes); the activity tree is a display snapshot
// of up to 256 agents, so it keeps less and Inspect shows the rest.
const (
	agentTypeRunes = 120
	briefRunes     = 2000
	detailRunes    = 400
	outcomeRunes   = 2000
)

// foldReported folds what an agent_status event’s Data reports into the
// activity: the brief a sub-agent was spawned with, its latest progress line
// while it works, its reported outcome once its run ended, and its token and
// tool-call counts. The fields are
// as the Claude worker (status.ts) and the Codex adapter (status.go) journal
// them.
func foldReported(a *agent.Activity, ev agent.Event) {
	if len(ev.Data) == 0 {
		return
	}
	var d struct {
		Prompt       string `json:"prompt"`
		Summary      string `json:"summary"`
		Message      string `json:"message"`
		SubagentType string `json:"subagentType"`
		Usage        *struct {
			TotalTokens int64 `json:"totalTokens"`
			ToolUses    int64 `json:"toolUses"`
		} `json:"usage"`
	}
	if json.Unmarshal(ev.Data, &d) != nil {
		return
	}
	if d.Usage != nil {
		// Cumulative figures: a late or out-of-order report never lowers them.
		a.Tokens = max(a.Tokens, d.Usage.TotalTokens)
		a.ToolUses = max(a.ToolUses, d.Usage.ToolUses)
	}
	if d.SubagentType != "" {
		a.AgentType = agent.BoundedRunes(d.SubagentType, agentTypeRunes)
	}
	// Only a spawn quotes a prompt (the adapters see to it), and the first
	// one is the brief the sub-agent started with.
	if d.Prompt != "" && a.Brief == "" {
		a.Brief = agent.BoundedRunes(d.Prompt, briefRunes)
	}
	text := d.Summary
	if text == "" {
		text = d.Message
	}
	if text == "" {
		return
	}
	switch a.Status {
	case agent.Done, agent.Failed, agent.Stopped, agent.Interrupted:
		a.Outcome = agent.BoundedRunes(text, outcomeRunes)
		a.Detail = ""
	default:
		a.Detail = agent.BoundedRunes(text, detailRunes)
	}
}

// touchLimit bounds the file touches kept for activity readers.
const touchLimit = 256

// touchKinds says what each file tool does to the path it names. Search
// tools name patterns and directories, and a shell command names nothing the
// Runner can read: neither leaves a touch.
var touchKinds = map[string]string{"Read": "read", "Edit": "edit", "Write": "edit", "MultiEdit": "edit", "NotebookEdit": "edit"}

// touchPath finds the path in a file tool's input, whether the input arrived
// as its JSON object or as that object's text cut short (a Write of a long
// file): the path leads either way.
var touchPath = regexp.MustCompile(`"(?:file_path|notebook_path)"\s*:\s*("(?:[^"\\]|\\.)*")`)

// touch records the files a starting tool call reads or changes: a Claude
// file tool's path, or the paths of a Codex file change.
func (e *Engine) touch(agentID string, ev agent.Event, now time.Time) {
	var call struct {
		Type   string          `json:"type"`
		Name   string          `json:"name"`
		Status string          `json:"status"`
		Input  json.RawMessage `json:"input"`
	}
	if json.Unmarshal(ev.Data, &call) != nil || call.Type != "tool_call" || call.Status != "running" {
		return
	}
	add := func(path, kind string) {
		if path == "" {
			return
		}
		next := int64(1)
		if n := len(e.state.Touches); n > 0 {
			next = e.state.Touches[n-1].Sequence + 1
		}
		e.state.Touches = append(e.state.Touches, agent.FileTouch{Sequence: next, Path: agent.BoundedRunes(path, 1024), AgentID: agentID, Kind: kind, At: now})
		if over := len(e.state.Touches) - touchLimit; over > 0 {
			e.state.Touches = append([]agent.FileTouch(nil), e.state.Touches[over:]...)
		}
	}
	if call.Name == "File changes" {
		// Codex names every file of one change at once.
		var changes []struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(call.Input, &changes) == nil {
			for _, change := range changes {
				add(change.Path, "edit")
			}
		}
		return
	}
	kind, ok := touchKinds[call.Name]
	if !ok {
		return
	}
	text := string(call.Input)
	var cut string
	if json.Unmarshal(call.Input, &cut) == nil {
		text = cut
	}
	if m := touchPath.FindStringSubmatch(text); m != nil {
		var path string
		if json.Unmarshal([]byte(m[1]), &path) == nil {
			add(path, kind)
		}
	}
}

// tail returns at most limit bytes from the end of text, on a rune boundary.
func tail(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := len(text) - limit
	for cut < len(text) && !utf8.RuneStart(text[cut]) {
		cut++
	}
	return text[cut:]
}

func snapshotStatus(s Snapshot) agent.Status {
	if s.Closed {
		if s.Fault == "native_exit_unconfirmed" {
			return agent.Unknown
		}
		return agent.Stopped
	}
	root := s.Agents["root"].Status
	if root == agent.Switching {
		return root
	}
	if s.Fault != "" {
		if root == agent.Unknown {
			return agent.Unknown
		}
		return agent.Failed
	}
	for _, pending := range s.Pending {
		if pending.Type == "question" {
			return agent.WaitingInput
		}
	}
	if len(s.Pending) > 0 {
		return agent.WaitingApproval
	}
	for id, child := range s.Agents {
		if id != "root" && (child.Status == agent.Running || child.Status == agent.Starting || child.Status == agent.WaitingApproval || child.Status == agent.WaitingInput) {
			return agent.Running
		}
	}
	return root
}

func SortedActivities(values map[string]agent.Activity) []agent.Activity {
	items := make([]agent.Activity, 0, len(values))
	for _, value := range values {
		items = append(items, value)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ID == "root" {
			return items[j].ID != "root"
		}
		if items[j].ID == "root" {
			return false
		}
		return items[i].ID < items[j].ID
	})
	return items
}
