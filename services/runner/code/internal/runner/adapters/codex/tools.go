package codex

import (
	"encoding/json"
	"path/filepath"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

const commandSchema = `{"type":"object","properties":{"action":{"type":"string","enum":["start","read","wait","cancel","actions","start_action","interactive","interactive_read","interactive_write","verify","test","review_diff"]},"input":{"type":"string"},"agentInput":{"type":"boolean"},"agentRead":{"type":"boolean"},"member":{"type":"string"},"base":{"type":"string"},"revision":{"type":"string"},"path":{"type":"string"},"mergeBase":{"type":"boolean"},"expected":{"type":"string"},"regression":{"type":"string"},"argv":{"type":"array","items":{"type":"string"}},"cwd":{"type":"string","description":"interactive: optional absolute directory inside the conversation workspace."},"id":{"type":"string"},"offset":{"type":"integer","minimum":0},"name":{"type":"string","description":"start_action: the workspace action to start, as actions lists it; omit for the default action."},"restart":{"type":"boolean","description":"start_action: restart it if it is running."}},"required":["action"],"additionalProperties":false}`

const reviewFindingSchema = `{"type":"object","properties":{"artifactAnchor":{"type":"string","description":"criterion:<id> or task:<key> in an artifact review."},"file":{"type":"string","description":"Workspace-relative repository/path."},"startLine":{"type":"integer","minimum":1},"endLine":{"type":"integer","minimum":1},"severity":{"type":"string","enum":["blocker","major","minor","nit"]},"title":{"type":"string"},"body":{"type":"string"},"key":{"type":"string","description":"Optional stable key for retrying the same finding."}},"required":["severity","title","body"],"oneOf":[{"required":["file","startLine"]},{"required":["artifactAnchor"]}],"additionalProperties":false}`

const settingsChangeSchema = `{"type":"object","properties":{"revision":{"type":"integer","minimum":1,"description":"The revision lazybox_get_settings returned. A stale revision is refused."},"reason":{"type":"string","description":"One or two plain sentences for the user: what changes and why."},"changes":{"type":"object","description":"Only the settings that change; each value replaces the current one whole.","properties":{"naming":{"type":"string","enum":["repositories","generated"]},"permission":{"type":"string","enum":["","ask","read-only","yolo"]},"context":{"type":"string","maxLength":32768},"claudeContext":{"type":"string","maxLength":16384},"codexContext":{"type":"string","maxLength":16384}},"additionalProperties":false}},"required":["revision","reason","changes"],"additionalProperties":false}`

// dynamicTools are the Runner tools an execution may call, by its purpose: the
// help assistant gets the documentation and settings tools, a coding agent the managed-command
// tool (and the browser tools when the Runner offers its agent browser), and
// other assistants (which have no Runner tools) none.
func dynamicTools(purpose string, browser bool) []map[string]any {
	switch {
	case purpose == agent.Consultant:
		return []map[string]any{{"type": "function", "name": agent.MissionReviewTool, "description": "Read the assigned review, inspect its pinned Git tree or file, submit a typed verdict, or request a delivery check. For submit/check supply the JSON request in payload.", "inputSchema": json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","enum":["view","tree","file","submit","check"]},"member":{"type":"string"},"path":{"type":"string"},"payload":{"type":"string"}},"required":["action"],"additionalProperties":false}`)}}
	case purpose == "help":
		return []map[string]any{
			{"type": "function", "name": agent.DocsSearchTool, "description": "Search the Lazybox documentation (the pages Help → Documentation shows) by a few words. Returns the best pages with their path, title and matching lines.", "inputSchema": json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","description":"A few words about the topic, such as \"switch subscription limit\"."}},"required":["query"],"additionalProperties":false}`)},
			{"type": "function", "name": agent.DocsReadTool, "description": "Read one Lazybox documentation page by the path search or the page list gives, such as guides/chat.md.", "inputSchema": json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"The page's path inside the documentation, such as guides/subscriptions.md."}},"required":["path"],"additionalProperties":false}`)},
			{"type": "function", "name": agent.SettingsReadTool, "description": "Read Lazybox's agent settings (Settings → Agents & workspaces) and their revision. Never returns credentials.", "inputSchema": json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)},
			{"type": "function", "name": agent.SettingsUpdateTool, "description": "Propose a change to Lazybox's agent settings. The user sees the reason and the proposed values and must allow it; nothing changes otherwise. Changeable: naming, permission, context, claudeContext, codexContext.", "inputSchema": json.RawMessage(settingsChangeSchema)},
		}
	case agent.IsAssistant(purpose):
		return nil
	}
	tools := []map[string]any{{"type": "function", "name": agent.CommandTool, "description": "Start, read, wait for or cancel a runner-owned command. Output remains available to independent human consoles. Start requires human approval. Never repeat a start after receiving its command id. interactive runs argv in a terminal for prompts or sign-in. It starts immediately in Full Access and asks for approval in other writable modes. Set agentInput to true for ordinary prompts. Use interactive_read with the returned id and offset to see prompts and exit status, and interactive_write with id and input to type exact text (include a newline to submit). For read-only observation set only agentRead to true (includes echoed input). For credentials omit both flags. Launch returns an id immediately. On waiting_for_person tell the person to use Show terminal. Use interactive_read for completion and a redacted private receipt. actions lists the workspace's actions (dev servers and the like, with their state and URL); start_action starts one by name (restart: true restarts it); read its output with its commandId.", "inputSchema": json.RawMessage(commandSchema)}}
	tools = append(tools, map[string]any{"type": "function", "name": agent.ReviewFindingTool, "description": "File one proposed finding in the current agent review. Only the assigned reviewer can call this; returns the saved finding ID.", "inputSchema": json.RawMessage(reviewFindingSchema)})
	if browser {
		for _, t := range agent.BrowserTools {
			tools = append(tools, map[string]any{"type": "function", "name": t.Name, "description": t.Description, "inputSchema": t.Schema})
		}
	}
	return tools
}

// toolOffered reports whether name is one of the dynamic tools purpose offers.
// A coding thread resumed from an earlier start may hold the browser tools
// whatever this Runner offers now; the Runner refuses them when browsing is off.
func toolOffered(purpose, name string) bool {
	for _, t := range dynamicTools(purpose, !agent.IsAssistant(purpose)) {
		if t["name"] == name {
			return true
		}
	}
	return false
}

// toolApproval is the approval card title of a dynamic tool call; empty when
// the call runs without asking, which reading settings, documentation and managed command state does.
func toolApproval(name string, args json.RawMessage) string {
	if name == agent.CommandTool && agent.ToolReplaySafe(name, args) {
		return ""
	}
	switch name {
	case agent.MissionReviewTool, agent.SettingsReadTool, agent.DocsSearchTool, agent.DocsReadTool, agent.ReviewFindingTool:
		return ""
	case agent.SettingsUpdateTool:
		return "Change Lazybox settings"
	}
	if agent.BrowserTool(name) {
		// The browser asks the person itself, per site, download and sign-in
		// (BROWSER.md); a second approval per click would teach them to click through.
		return ""
	}
	return "Run managed command tool"
}

// toolDeclined answers the agent when the user declines a dynamic tool call.
func toolDeclined(name string) string {
	if name == agent.SettingsUpdateTool {
		return "The user declined this settings change; nothing was saved."
	}
	return "Command declined"
}

// normalizedToolCall is the provider boundary. Consumers need no Codex item
// semantics, and reasoning/message items never become tool history.
func normalizedToolCall(raw json.RawMessage, completed bool) (json.RawMessage, error) {
	var p struct {
		Item struct {
			ID, Type, Tool, Status, Cwd                                         string
			Arguments, Command, Query, Changes, Result, AggregatedOutput, Error json.RawMessage
			CommandActions                                                      json.RawMessage
			ExitCode                                                            *int
			DurationMs                                                          *int64
		}
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	i := p.Item
	names := map[string]string{"commandExecution": "Shell command", "fileChange": "File changes", "mcpToolCall": "MCP tool", "dynamicToolCall": "Tool", "webSearch": "Web search", "imageView": "View image", "collabAgentToolCall": "Sub-agent"}
	name, ok := names[i.Type]
	if !ok || i.ID == "" {
		return nil, nil
	}
	if i.Tool != "" {
		name = i.Tool
	}
	status := "running"
	if completed {
		status = "completed"
	}
	if i.Status == "failed" || i.Status == "declined" || i.Status == "error" || (len(i.Error) > 0 && string(i.Error) != "null") || (i.ExitCode != nil && *i.ExitCode != 0) {
		status = "failed"
	}
	first := func(values ...json.RawMessage) json.RawMessage {
		for _, v := range values {
			if len(v) > 0 && string(v) != "null" {
				if len(v) > 32768 {
					var text string
					if json.Unmarshal(v, &text) != nil {
						text = string(v)
					}
					if len(text) > 32768 {
						text = text[:32768]
					}
					bounded, _ := json.Marshal(text + "\n[Tool preview truncated]")
					return bounded
				}
				return v
			}
		}
		return nil
	}
	input := first(i.Arguments, i.Command, i.Query, i.Changes)
	if i.Type == "collabAgentToolCall" {
		// What the parent asked of which sub-agents; the input a reader needs.
		var collab struct {
			Item struct {
				Prompt            *string  `json:"prompt"`
				ReceiverThreadIDs []string `json:"receiverThreadIds"`
			} `json:"item"`
		}
		_ = json.Unmarshal(raw, &collab)
		spawn := map[string]any{}
		if collab.Item.Prompt != nil && *collab.Item.Prompt != "" {
			spawn["prompt"] = agent.BoundedRunes(*collab.Item.Prompt, briefLimit)
		}
		if len(collab.Item.ReceiverThreadIDs) > 0 {
			spawn["receiverThreadIds"] = collab.Item.ReceiverThreadIDs
		}
		if i.Tool != "" {
			spawn["tool"] = i.Tool
		}
		if len(spawn) > 0 {
			input, _ = json.Marshal(spawn)
		}
	}
	out := struct {
		Type, ID, Name, Status string
		Input, Output          json.RawMessage
	}{Type: "tool_call", ID: i.ID, Name: name, Status: status, Input: input, Output: first(i.Result, i.AggregatedOutput, i.Error)}
	// A failed command may have an empty output and a separate spawn error.
	if i.Type == "commandExecution" && status == "failed" && len(i.Error) > 0 && string(i.Error) != "null" && string(i.Error) != `""` {
		var detail struct{ Message string }
		var output string
		if json.Unmarshal(i.Error, &detail) != nil {
			_ = json.Unmarshal(i.Error, &detail.Message)
		}
		if detail.Message != "" {
			if json.Unmarshal(i.AggregatedOutput, &output) == nil && output != "" && output != detail.Message {
				detail.Message += "\n" + output
			}
			out.Output, _ = json.Marshal(agent.BoundedRunes(detail.Message, briefLimit))
		} else if string(out.Output) == `""` {
			out.Output = first(i.Error)
		}
	}
	// Keep the JSON vocabulary identical across adapters.
	call := map[string]any{"type": out.Type, "id": out.ID, "name": out.Name, "status": out.Status, "input": out.Input, "output": out.Output}
	// What a transcript line says of a command: how it ended, how long it
	// took, where it ran, and what Codex parsed it as (a read, a search).
	if i.ExitCode != nil {
		call["exitCode"] = *i.ExitCode
	}
	if i.DurationMs != nil {
		call["durationMs"] = *i.DurationMs
	}
	if i.Cwd != "" {
		call["cwd"] = i.Cwd
	}
	if len(i.CommandActions) > 0 && string(i.CommandActions) != "null" && string(i.CommandActions) != "[]" && len(i.CommandActions) <= 4096 {
		call["actions"] = i.CommandActions
	}
	// Stated once, as the item starts: it names its files from then on.
	if !completed {
		if files := toolFiles(i.Changes, i.CommandActions, i.Cwd, i.Type); len(files) > 0 {
			call["files"] = files
		}
	}
	return json.Marshal(call)
}

// toolFiles are the files an item reads or changes (agent.ToolFile): every
// file of a change, what Codex parsed a command as reading, and, where Codex
// gave up on a script (an unknown action), the files its reading commands
// name (scriptReads). Use the whole item, whose preview may be cut.
func toolFiles(changes, actions json.RawMessage, cwd, itemType string) []agent.ToolFile {
	var edits []struct{ Path string }
	_ = json.Unmarshal(changes, &edits)
	var parsed []struct{ Type, Path, Command string }
	parseErr := json.Unmarshal(actions, &parsed)
	files := make([]agent.ToolFile, 0, len(edits)+len(parsed))
	for _, edit := range edits {
		files = append(files, agent.ToolFile{Path: edit.Path, Kind: "edit"})
	}
	for _, action := range parsed {
		if action.Type != "read" || action.Path == "" {
			continue
		}
		// A command names a file from where it runs.
		path := action.Path
		if cwd != "" && !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		files = append(files, agent.ToolFile{Path: path, Kind: "read"})
	}
	if itemType == "commandExecution" && parseErr == nil && len(parsed) == 1 && parsed[0].Type == "unknown" {
		for _, path := range scriptReads(parsed[0].Command, cwd) {
			files = append(files, agent.ToolFile{Path: path, Kind: "read"})
		}
	}
	return agent.ToolFiles(files)
}

// planToolCall is Codex's plan update in the normalized tool-call shape,
// named like its update_plan tool, one call per turn.
func planToolCall(raw json.RawMessage) json.RawMessage {
	var p struct {
		TurnID      string          `json:"turnId"`
		Explanation *string         `json:"explanation"`
		Plan        json.RawMessage `json:"plan"`
	}
	if json.Unmarshal(raw, &p) != nil || p.TurnID == "" || len(p.Plan) == 0 || string(p.Plan) == "null" {
		return nil
	}
	input := map[string]any{"plan": p.Plan}
	if p.Explanation != nil && *p.Explanation != "" {
		input["explanation"] = *p.Explanation
	}
	out, _ := json.Marshal(map[string]any{"type": "tool_call", "id": "plan:" + p.TurnID, "name": "update_plan", "status": "completed", "input": input})
	return out
}

// browserContent is a browser tool's result as Codex content items: its text,
// and a screenshot as an image.
func browserContent(text string) []any {
	r := agent.ParseBrowserResult(text)
	items := []any{map[string]string{"type": "inputText", "text": r.Text}}
	if r.Image != nil {
		items = append(items, map[string]string{"type": "inputImage", "imageUrl": "data:" + r.Image.MediaType + ";base64," + r.Image.Data})
	}
	return items
}
