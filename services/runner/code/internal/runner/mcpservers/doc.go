// Package mcpservers keeps the person's MCP servers: the ones Lazybox gives
// every coding agent, whichever provider and subscription runs it.
//
// Claude Code and Codex each keep MCP servers in their own configuration
// (~/.claude.json, ~/.codex/config.toml). A Lazybox subscription runs its
// provider in a private configuration directory (internal/accounts), which
// holds none of them, so a server added with `claude mcp add` never reached a
// Lazybox conversation. The Registry is the one list that does; Discover
// reads the providers' own files so the person can bring a server over
// instead of typing it again. MCP.md is the design.
package mcpservers
