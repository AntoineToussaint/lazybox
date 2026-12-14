package engine

import (
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// A snapshot saved while an earlier Claude worker had taken a backgrounded
// shell command's call for a forked run: restored, that phantom ends; the
// command (its own task), a forked Skill and the main agent run on.
func TestRestoreEndsPhantomShellForks(t *testing.T) {
	agents := map[string]agent.Activity{
		"root":                           {ID: "root", Kind: "agent", Status: agent.Running},
		"attempt-0:claude-tool:toolu_01": {ID: "attempt-0:claude-tool:toolu_01", Name: "Bash", Kind: "Bash", Status: agent.Running, Phase: "working"},
		"attempt-0:claude-tool:toolu_02": {ID: "attempt-0:claude-tool:toolu_02", Name: "Bash", Kind: "Bash", Status: agent.Done},
		"attempt-0:claude-task:b1":       {ID: "attempt-0:claude-task:b1", NativeID: "b1", Name: "Regenerate code", Kind: "local_bash", Status: agent.Running},
		"attempt-0:claude-tool:toolu_03": {ID: "attempt-0:claude-tool:toolu_03", NativeID: "b2", Name: "Run tests", Kind: "local_bash", Status: agent.Running},
		"attempt-0:claude-tool:skill-1":  {ID: "attempt-0:claude-tool:skill-1", Name: "code-review", Kind: "skill", Status: agent.Running},
	}
	endPhantomShellForks(agents)
	want := map[string]agent.Status{
		"root": agent.Running, "attempt-0:claude-tool:toolu_01": agent.Done, "attempt-0:claude-tool:toolu_02": agent.Done,
		"attempt-0:claude-task:b1": agent.Running, "attempt-0:claude-tool:toolu_03": agent.Running, "attempt-0:claude-tool:skill-1": agent.Running,
	}
	for id, status := range want {
		if agents[id].Status != status {
			t.Errorf("%s: %s, want %s", id, agents[id].Status, status)
		}
	}
	if a := agents["attempt-0:claude-tool:toolu_01"]; a.Phase != "" {
		t.Errorf("the ended phantom keeps a phase: %+v", a)
	}
}
