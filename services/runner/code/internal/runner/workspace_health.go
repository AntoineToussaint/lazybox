package runner

import (
	"context"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/codecheckpoints"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
)

// healthCheckTimeout bounds one background health check of a workspace; at
// Runner start each workspace has its own.
const healthCheckTimeout = 2 * time.Minute

// CheckWorkspaceHealth checks workspace id's repositories in the background
// ("" checks every workspace): at Runner start, when an agent opens the
// workspace, and when a turn could not checkpoint one of them (a repair
// checks before it answers). Requests never run it: they read
// collections.Health.
// Asked again while a check of the same workspace runs, that check runs once
// more when it ends: a change it may have missed is seen, and checks never
// pile up.
func (b *Bench) CheckWorkspaceHealth(id string) {
	if b.Collections == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	if b.healthChecking == nil {
		b.healthChecking = map[string]bool{}
	}
	if _, running := b.healthChecking[id]; running {
		b.healthChecking[id] = true
		return
	}
	b.healthChecking[id] = false
	b.watchers.Add(1)
	b.healthChecks.Add(1)
	go func() {
		defer b.watchers.Done()
		defer b.healthChecks.Done()
		for {
			if id == "" {
				b.Collections.CheckAllHealth(b.ctx, healthCheckTimeout)
			} else {
				ctx, cancel := context.WithTimeout(b.ctx, healthCheckTimeout)
				_, _ = b.Collections.CheckHealth(ctx, id)
				cancel()
			}
			b.mu.Lock()
			if !b.healthChecking[id] || b.closed {
				delete(b.healthChecking, id)
				b.mu.Unlock()
				return
			}
			b.healthChecking[id] = false
			b.mu.Unlock()
		}
	}()
}

// checkpointMissed re-checks the workspace when a turn could not checkpoint
// one of its repositories: the cause is shown where the person works.
func (b *Bench) checkpointMissed(workspace string, point codecheckpoints.Point) {
	if workspace == "" {
		return
	}
	for _, repo := range point.Repos {
		if repo.Error != "" {
			b.CheckWorkspaceHealth(workspace)
			return
		}
	}
}

// workspaceHealthBriefing is what an agent opening a workspace is told about
// its broken repositories, "" when every one works.
func (b *Bench) workspaceHealthBriefing(workspace string) string {
	if b.Collections == nil || workspace == "" {
		return ""
	}
	var lines []string
	for _, h := range b.Collections.Health(workspace) {
		if h.State != collections.Healthy {
			lines = append(lines, "- "+h.Member+": "+h.Detail)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "## Repositories in this workspace that do not work\n" + strings.Join(lines, "\n") +
		"\nDo not edit, build or commit in them: Git cannot be trusted there, and files you write may be lost. Tell the person; Lazybox shows each one on the workspace with Repair or Delete."
}
