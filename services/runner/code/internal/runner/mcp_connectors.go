package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/adapters/claude"
)

// A claude.ai connector (Slack, Gmail…) belongs to a claude.ai account, not
// to Lazybox: each Claude subscription has the connectors of its own
// account, and Lazybox may not read or copy that account's sign-in
// (CLAUDE_COMPLIANCE.md). What it can do is say which subscription has which,
// so a difference is visible before it matters (MCP.md, "claude.ai
// connectors"). The listing asks each subscription's own Claude Code, like
// the quota refresh: no prompt, no usage, and the credential stays in it.

// ConnectorAccount is one Claude subscription's connectors as last listed.
type ConnectorAccount struct {
	ProfileID  string    `json:"profileId"`
	Label      string    `json:"label,omitempty"`
	Connectors []string  `json:"connectors"`
	ListedAt   time.Time `json:"listedAt,omitzero"`
	Error      string    `json:"error,omitempty"`
}

// connectorListings keeps the last listing of each subscription, in
// state/mcp-connectors.json.
type connectorListings struct {
	path string
	mu   sync.Mutex
	byID map[string]ConnectorAccount
	// list asks one subscription; tests replace it.
	list func(ctx context.Context, b *Bench, p accounts.Profile) ([]string, error)
}

func openConnectorListings(path string) *connectorListings {
	c := &connectorListings{path: path, byID: map[string]ConnectorAccount{}, list: listClaudeConnectors}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &c.byID)
	}
	return c
}

// connectorRefreshLimit bounds one subscription's listing: Claude Code
// fetches the connectors from claude.ai after it starts.
const connectorRefreshLimit = 45 * time.Second

func listClaudeConnectors(ctx context.Context, b *Bench, p accounts.Profile) ([]string, error) {
	env, err := b.profileEnv(p)
	if err != nil {
		return nil, err
	}
	home := p.Home
	if home == "" {
		home = os.TempDir()
	}
	listing, err := claude.ListConnectors(ctx, b.Config.Node, b.Config.Worker, claudeProgram(b.Config), env, home)
	if err != nil {
		return nil, err
	}
	if listing.Login == "other" {
		return nil, errors.New("not signed in with a claude.ai account: it has no connectors")
	}
	return listing.Connectors, nil
}

// connectorProfiles are the subscriptions that can have claude.ai
// connectors: every Claude one.
func (b *Bench) connectorProfiles() []accounts.Profile {
	out := []accounts.Profile{}
	for _, p := range b.Profiles() {
		if p.Provider == "claude" {
			out = append(out, p)
		}
	}
	return out
}

// MCPConnectorAccounts are the last listings of the current Claude
// subscriptions, in their order; one never listed has no ListedAt.
func (b *Bench) MCPConnectorAccounts() []ConnectorAccount {
	out := []ConnectorAccount{}
	if b.connectors == nil {
		return out
	}
	b.connectors.mu.Lock()
	defer b.connectors.mu.Unlock()
	for _, p := range b.connectorProfiles() {
		a := b.connectors.byID[p.ID]
		a.ProfileID, a.Label = p.ID, p.Label
		if a.Label == "" {
			a.Label = p.ID
		}
		if a.Connectors == nil {
			a.Connectors = []string{}
		}
		out = append(out, a)
	}
	return out
}

// RefreshMCPConnectors lists again the connectors of every Claude
// subscription, three at a time. A subscription that fails keeps its last
// list, with the reason.
func (b *Bench) RefreshMCPConnectors(ctx context.Context) error {
	if b.connectors == nil {
		return errNoMCP
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return errRefreshBusy
	}
	b.starts.Add(1)
	b.mu.Unlock()
	defer b.starts.Done()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if b.ctx != nil {
		defer context.AfterFunc(b.ctx, cancel)()
	}
	profiles := b.connectorProfiles()
	slots := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for _, p := range profiles {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			one, stop := context.WithTimeout(ctx, connectorRefreshLimit)
			names, err := b.connectors.list(one, b, p)
			stop()
			b.connectors.mu.Lock()
			defer b.connectors.mu.Unlock()
			a := b.connectors.byID[p.ID]
			a.ProfileID = p.ID
			if err != nil {
				a.Error = "could not list its connectors: " + err.Error()
			} else {
				sort.Strings(names)
				a.Connectors, a.ListedAt, a.Error = append([]string{}, names...), time.Now(), ""
			}
			b.connectors.byID[p.ID] = a
		}()
	}
	wg.Wait()
	return b.connectors.save()
}

func (c *connectorListings) save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	data, err := json.MarshalIndent(c.byID, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err = os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// connectorsOf are the connectors subscription id had when last listed, and
// whether it was ever listed.
func (b *Bench) connectorsOf(id string) ([]string, bool) {
	if b.connectors == nil {
		return nil, false
	}
	b.connectors.mu.Lock()
	defer b.connectors.mu.Unlock()
	a, ok := b.connectors.byID[id]
	return a.Connectors, ok && !a.ListedAt.IsZero()
}

// MissingConnectors are the claude.ai connectors subscription from has and
// subscription to lacks, as last listed: what a conversation moved from one
// to the other loses; and whether that is known. Nothing is lost while the
// setting keeps connectors off (no conversation has them), or when from was
// never listed or has none. It is not known when to was never listed.
func (b *Bench) MissingConnectors(from, to string) ([]string, bool) {
	if from == to || b.Preferences == nil || !b.Preferences.Snapshot().ClaudeAIConnectors {
		return nil, true
	}
	have, ok := b.connectorsOf(from)
	if !ok || len(have) == 0 {
		return nil, true
	}
	next, ok := b.connectorsOf(to)
	if !ok {
		return nil, false
	}
	in := map[string]bool{}
	for _, n := range next {
		in[n] = true
	}
	var out []string
	for _, n := range have {
		if !in[n] {
			out = append(out, n)
		}
	}
	return out, true
}
