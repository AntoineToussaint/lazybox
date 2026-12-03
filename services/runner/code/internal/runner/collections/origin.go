package collections

import (
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources"
	"sort"
)

type Origin = sources.Origin

// StartedFrom lists the workspaces (archived ones included, deleted ones not)
// started from provider/key, the most recent first.
func (m *Manager) StartedFrom(provider, key string) []Collection {
	out := []Collection{}
	for _, c := range m.List() {
		if c.Origin.Same(provider, key) {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Origin.StartedAt.After(out[j].Origin.StartedAt) })
	return out
}

// Branches lists every branch a workspace on this Runner holds or held, so a
// new workspace can pick one that is not taken. The workspace of requestKey
// (a retry of the same start) is left out: its branch is its own.
func (m *Manager) Branches(requestKey string) map[string]bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]bool{}
	for _, c := range m.items {
		if requestKey != "" && c.RequestKey == requestKey {
			continue
		}
		for _, member := range c.Members {
			if member.Branch != "" {
				out[member.Branch] = true
			}
		}
	}
	return out
}
