package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// mcpConfig is the person's MCP servers as configuration overrides of one
// thread: [mcp_servers.<name>] tables, layered over the ones in the
// subscription's own config.toml. Codex speaks stdio and streamable HTTP; a
// server of the older SSE transport is left out.
func mcpConfig(servers []agent.MCPServer) map[string]any {
	config := map[string]any{}
	for _, s := range servers {
		table := map[string]any{"enabled": true}
		switch s.Transport {
		case agent.MCPStdio:
			table["command"] = s.Command
			table["args"] = append([]string{}, s.Args...)
			if len(s.Env) > 0 {
				table["env"] = s.Env
			}
		case agent.MCPHTTP:
			table["url"] = s.URL
			if len(s.Headers) > 0 {
				table["http_headers"] = s.Headers
			}
		default:
			continue
		}
		// The name is written bare: app-server splits an override's key at
		// its dots and reads no TOML quoting, so a quoted name becomes a
		// server called "name" with the quotes (codex-cli 0.171). A managed
		// server's name has no dot (mcpservers.Server.Validate).
		config["mcp_servers."+s.Name] = table
	}
	return config
}

// listMcpServers is the thread's MCP servers: each one's state, where it is
// configured, its tools by name and its origin. Connection details, resource
// URIs and tool definitions stay in app-server. managed names the servers
// Lazybox gave the thread (mcpConfig).
func listMcpServers(ctx context.Context, p caller, thread string, managed map[string]bool) (agent.MCPStatusList, error) {
	list := agent.MCPStatusList{Servers: []agent.MCPStatus{}}
	cursor := ""
	for range 8 {
		params := map[string]any{"threadId": thread, "detail": "toolsAndAuthOnly", "limit": 32}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := p.Call(ctx, "mcpServerStatus/list", params)
		if err != nil {
			return list, fmt.Errorf("could not list MCP servers: %w", err)
		}
		var page struct {
			Data []struct {
				Name          string                     `json:"name"`
				Tools         map[string]json.RawMessage `json:"tools"`
				ToolsError    string                     `json:"toolsError"`
				RuntimeStatus string                     `json:"runtimeStatus"`
				AuthStatus    string                     `json:"authStatus"`
				PluginID      string                     `json:"pluginId"`
				HTTPOrigin    string                     `json:"httpOrigin"`
			} `json:"data"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return list, fmt.Errorf("could not read MCP server list: %w", err)
		}
		for _, server := range page.Data {
			status := agent.MCPStatus{Name: server.Name, Status: "connected", Group: "provider", Tools: len(server.Tools), URL: server.HTTPOrigin}
			switch {
			case managed[server.Name]:
				status.Group = "lazybox"
			case server.PluginID != "":
				status.Group = "plugin"
			}
			switch server.RuntimeStatus {
			case "disabled", "failed":
				status.Status = server.RuntimeStatus
			case "cancelled":
				status.Status = "failed"
			case "starting", "notStarted":
				status.Status = "starting"
			case "authenticationRequired":
				status.Status = "needs-auth"
			}
			if status.Status == "failed" {
				status.Error = server.ToolsError
			}
			for name := range server.Tools {
				status.ToolNames = append(status.ToolNames, name)
			}
			sort.Strings(status.ToolNames)
			// A remote server that is not signed in, or that asks to be:
			// app-server runs its OAuth sign-in (mcpServer/oauth/login).
			if server.HTTPOrigin != "" && (status.Status == "needs-auth" || server.AuthStatus == "notLoggedIn") {
				status.Actions = []string{agent.MCPSignIn}
			}
			list.Servers = append(list.Servers, status)
		}
		if page.NextCursor == "" {
			return list, nil
		}
		if page.NextCursor == cursor {
			break
		}
		cursor = page.NextCursor
	}
	list.More = true
	return list, nil
}

// mcpServersEvent is the `mcp_servers` event of a list: its summary line,
// and the list as data.
func mcpServersEvent(list agent.MCPStatusList, operation string) agent.Event {
	data, _ := json.Marshal(list)
	return agent.Event{Type: "mcp_servers", Text: agent.MCPSummary(list), Data: data, OperationID: operation}
}

// signInMcpServer starts the OAuth sign-in of a remote server and answers
// the page the person opens to finish it. app-server waits for the browser
// to come back to it, then says so (mcpServer/oauthLogin/completed).
func signInMcpServer(ctx context.Context, p caller, thread, name string) (string, error) {
	raw, err := p.Call(ctx, "mcpServer/oauth/login", map[string]any{"name": name, "threadId": thread})
	if err != nil {
		return "", fmt.Errorf("could not start the sign-in of %s: %w", name, err)
	}
	var response struct {
		URL string `json:"authorizationUrl"`
	}
	if err = json.Unmarshal(raw, &response); err != nil || !strings.HasPrefix(response.URL, "https://") && !strings.HasPrefix(response.URL, "http://") {
		return "", fmt.Errorf("Codex gave no sign-in page for %s", name)
	}
	return response.URL, nil
}

func mcpNames(servers []agent.MCPServer) map[string]bool {
	names := map[string]bool{}
	for _, s := range servers {
		names[s.Name] = true
	}
	return names
}

// relistMcpServers lists the servers again after something changed them.
func (s *session) relistMcpServers() {
	ctx, cancel := context.WithTimeout(s.ctx, 8*time.Second)
	defer cancel()
	if list, err := listMcpServers(ctx, s.p, s.Reference(), s.mcp); err == nil {
		s.emit(mcpServersEvent(list, ""))
	}
}

// startedWith are the person's servers a re-attached thread was started
// with: the names kept with it, or, for a thread kept before they were, the
// ones the registry has now.
func startedWith(kept []string, now []agent.MCPServer) map[string]bool {
	if kept == nil {
		return mcpNames(now)
	}
	names := map[string]bool{}
	for _, name := range kept {
		names[name] = true
	}
	return names
}

func sortedNames(names map[string]bool) []string {
	out := make([]string, 0, len(names))
	for name := range names {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
