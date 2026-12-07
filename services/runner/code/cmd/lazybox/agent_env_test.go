package main

import (
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
)

// agentEnv is the environment an agent's commands run with: its own scoped
// endpoint and its session.
func agentEnv(t *testing.T, native *agenttest.Session, session string) map[string]string {
	t.Helper()
	for _, entry := range native.Open.Env {
		if v, ok := strings.CutPrefix(entry, "LAZYBOX_V2_ENDPOINT="); ok {
			return map[string]string{"LAZYBOX_V2_ENDPOINT": v, "LAZYBOX_V2_SESSION_ID": session}
		}
	}
	t.Fatal("agent has no endpoint")
	return nil
}
