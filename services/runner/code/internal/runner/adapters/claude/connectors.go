package claude

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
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
	var listing ConnectorListing
	err := accountQuery(ctx, node, worker, binary, env, cwd, "account_connectors", &listing)
	return listing, err
}

// ListModels asks a dedicated SDK worker for its models without starting a turn.
func ListModels(ctx context.Context, node, worker, binary string, env []string, cwd string) ([]agent.ModelChoice, error) {
	var models []agent.ModelChoice
	err := accountQuery(ctx, node, worker, binary, env, cwd, "account_models", &models)
	return models, err
}

func accountQuery(ctx context.Context, node, worker, binary string, env []string, cwd, method string, result any) error {
	if worker == "" {
		return errors.New("Claude SDK worker is not configured")
	}
	if node == "" {
		node = "node"
	}
	p, err := jsonl.Start(ctx, node, []string{worker}, env, cwd)
	if err != nil {
		return err
	}
	defer p.Close()
	raw, err := p.Call(ctx, method, map[string]string{"cwd": cwd, "binary": binary})
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, result)
}
