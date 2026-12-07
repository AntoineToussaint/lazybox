package claude

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/adapters/jsonl"
)

// ConnectorListing is what Claude Code reports of the account it runs as:
// how it is signed in ("claude.ai", "other" or "unknown") and the names of
// the account's claude.ai connectors (Claude's cloud MCP servers).
type ConnectorListing struct {
	Login      string   `json:"login"`
	Connectors []string `json:"connectors"`
}

// ListConnectors asks the pinned native SDK, run in env (the account's own
// CLAUDE_CONFIG_DIR), which claude.ai connectors the account has. Like
// ReadUsage it submits no prompt and creates no Engine execution, and the
// credential stays inside the worker's Claude Code. The worker is stopped
// before this returns.
func ListConnectors(ctx context.Context, node, worker, binary string, env []string, cwd string) (ConnectorListing, error) {
	if worker == "" {
		return ConnectorListing{}, errors.New("Claude SDK worker is not configured")
	}
	if node == "" {
		node = "node"
	}
	p, err := jsonl.Start(ctx, node, []string{worker}, env, cwd)
	if err != nil {
		return ConnectorListing{}, err
	}
	defer p.Close()
	raw, err := p.Call(ctx, "account_connectors", map[string]string{"cwd": cwd, "binary": binary})
	if err != nil {
		return ConnectorListing{}, err
	}
	var listing ConnectorListing
	if err = json.Unmarshal(raw, &listing); err != nil {
		return ConnectorListing{}, err
	}
	return listing, nil
}
