package runner

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/adapters/claude"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/adapters/codex"
)

type modelKey struct{ provider, profile string }
type accountModels struct {
	choices []agent.ModelChoice
	expires time.Time
}

// A commands-only update must not erase an earlier model list. This runs
// under the engine lock, including when startup beat hook registration.
func (b *Bench) observeModels(p accounts.Profile, data json.RawMessage) {
	var event struct{ Models []agent.ModelChoice }
	if len(data) > 256<<10 || json.Unmarshal(data, &event) != nil || len(event.Models) > 256 {
		return
	}
	b.rememberModels(p, event.Models)
}

func (b *Bench) rememberModels(p accounts.Profile, choices []agent.ModelChoice) bool {
	if p.ID == "" || len(choices) == 0 {
		return false
	}
	for _, m := range choices {
		if agent.ValidModel(m.Value) != nil {
			return false
		}
	}
	b.discovered.Store(modelKey{p.Provider, p.ID}, accountModels{choices, time.Now().Add(6 * time.Hour)})
	return true
}

func (b *Bench) accountModels(provider, id string) []agent.ModelChoice {
	if v, ok := b.discovered.Load(modelKey{provider, id}); ok {
		list := v.(accountModels)
		if time.Now().Before(list.expires) {
			return list.choices
		}
	}
	return nil
}

// SyncModels is owner-initiated. Never sign in, launch a turn or send a
// profile identifier to the web catalog. Other availability reads stay passive.
func (b *Bench) SyncModels(ctx context.Context, id string) string {
	if b.ReloadProfiles() != nil {
		return "Could not load profiles."
	}
	for _, p := range b.Profiles() {
		if p.ID != id {
			continue
		}
		status := b.refreshAccountModels(ctx, p)
		if b.modelFeed != nil {
			status += " " + b.modelFeed.Refresh(ctx)
		}
		return status
	}
	return "Profile unavailable. Choose another account."
}

func (b *Bench) refreshAccountModels(ctx context.Context, p accounts.Profile) string {
	if p.Provider != "claude" && p.Provider != "codex" {
		if len(b.accountModels(p.Provider, p.ID)) == 0 {
			return "Start a conversation to discover agent models."
		}
		return "Using models reported by conversations."
	}
	if b.claudeSignInAllowed(p) != nil {
		return "Claude subscription sign-in is disabled."
	}
	const failed = "Could not refresh agent models. Kept previous choices."
	env, err := b.profileEnv(p)
	if err != nil {
		return failed
	}
	cwd, err := os.MkdirTemp("", "lazybox-model-sync-")
	if err != nil {
		return failed
	}
	defer os.RemoveAll(cwd)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var choices []agent.ModelChoice
	if p.Provider == "codex" {
		choices, err = codex.ListModels(ctx, b.Config.CodexBinary, env, cwd)
	} else {
		choices, err = claude.ListModels(ctx, b.Config.Node, b.Config.Worker, claudeProgram(b.Config), env, cwd)
	}
	if err != nil || !b.rememberModels(p, choices) {
		return failed
	}
	return "Agent model list refreshed."
}

// Probe once per active direct account, regardless of the number of tabs.
// A fresh listing avoids relying on a long-running SDK's startup snapshot.
func (b *Bench) activeModelProfiles() []accounts.Profile {
	active := map[modelKey]bool{}
	for _, e := range b.List() {
		if e.Engine != nil && e.Options.Gateway == nil && !e.Engine.Snapshot().Closed {
			active[modelKey{e.Profile.Provider, e.Profile.ID}] = true
		}
	}
	var profiles []accounts.Profile
	for _, p := range b.Profiles() {
		if (p.Provider == "claude" || p.Provider == "codex") && active[modelKey{p.Provider, p.ID}] {
			profiles = append(profiles, p)
		}
	}
	return profiles
}

func (b *Bench) watchAccountModels() {
	b.watchers.Add(1)
	go func() {
		defer b.watchers.Done()
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-b.ctx.Done():
				return
			case <-ticker.C:
				for _, p := range b.activeModelProfiles() {
					if b.ctx.Err() != nil {
						return
					}
					b.refreshAccountModels(b.ctx, p)
				}
			}
		}
	}()
}
