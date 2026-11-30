package acp

import (
	"sort"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// mcpServers is the person's MCP servers as session/new takes them. Every
// ACP agent runs a stdio server; a remote one is given only to an agent whose
// mcpCapabilities name its transport. Never nil: the field is required.
func mcpServers(servers []agent.MCPServer, http, sse bool) []any {
	out := []any{}
	for _, s := range servers {
		switch {
		case s.Transport == agent.MCPStdio:
			args := s.Args
			if args == nil {
				args = []string{}
			}
			out = append(out, map[string]any{"name": s.Name, "command": s.Command, "args": args, "env": pairs(s.Env)})
		case (s.Transport == agent.MCPHTTP && http) || (s.Transport == agent.MCPSSE && sse):
			out = append(out, map[string]any{"type": s.Transport, "name": s.Name, "url": s.URL, "headers": pairs(s.Headers)})
		}
	}
	return out
}

// pairs is a map as ACP's name/value list, by name.
func pairs(values map[string]string) []map[string]string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]map[string]string, 0, len(names))
	for _, name := range names {
		out = append(out, map[string]string{"name": name, "value": values[name]})
	}
	return out
}
