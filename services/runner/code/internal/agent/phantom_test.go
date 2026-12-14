package agent

import (
	"testing"
	"time"
)

// A snapshot saved while an earlier Claude worker had taken a backgrounded
// shell command's call for a forked run: the phantom ends, stamped now; the
// command (its own task), a forked Skill and the main agent run on.
func TestEndPhantomShellForks(t *testing.T) {
	long := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	agents := map[string]Activity{
		"root":                           {ID: "root", Kind: "agent", Status: Running},
		"attempt-0:claude-tool:toolu_01": {ID: "attempt-0:claude-tool:toolu_01", Name: "Bash", Kind: "Bash", Status: Running, Phase: "working", UpdatedAt: long},
		"attempt-0:claude-tool:toolu_02": {ID: "attempt-0:claude-tool:toolu_02", Name: "Monitor", Kind: "Monitor", Status: Starting},
		"attempt-0:claude-tool:toolu_03": {ID: "attempt-0:claude-tool:toolu_03", Name: "Bash", Kind: "Bash", Status: Done, UpdatedAt: long},
		"attempt-0:claude-task:b1":       {ID: "attempt-0:claude-task:b1", NativeID: "b1", Name: "Regenerate code", Kind: "local_bash", Status: Running},
		"attempt-0:claude-tool:toolu_04": {ID: "attempt-0:claude-tool:toolu_04", NativeID: "b2", Name: "Run tests", Kind: "local_bash", Status: Running},
		"attempt-0:claude-tool:skill-1":  {ID: "attempt-0:claude-tool:skill-1", Name: "code-review", Kind: "skill", Status: Running},
	}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	EndPhantomShellForks(agents, now)
	want := map[string]Status{
		"root": Running, "attempt-0:claude-tool:toolu_01": Done, "attempt-0:claude-tool:toolu_02": Done, "attempt-0:claude-tool:toolu_03": Done,
		"attempt-0:claude-task:b1": Running, "attempt-0:claude-tool:toolu_04": Running, "attempt-0:claude-tool:skill-1": Running,
	}
	for id, status := range want {
		if agents[id].Status != status {
			t.Errorf("%s: %s, want %s", id, agents[id].Status, status)
		}
	}
	if a := agents["attempt-0:claude-tool:toolu_01"]; a.Phase != "" || !a.UpdatedAt.Equal(now) || !a.PhaseSince.Equal(now) {
		t.Errorf("the ended phantom says when it ended: %+v", a)
	}
	if a := agents["attempt-0:claude-tool:toolu_03"]; !a.UpdatedAt.Equal(long) {
		t.Errorf("an agent already finished is left as it was: %+v", a)
	}
}
