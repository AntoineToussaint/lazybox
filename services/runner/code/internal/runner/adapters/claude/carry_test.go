package claude

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A switch carries the conversation's transcript and its sub-agents' records
// into the new account's directory, where Claude resumes it; nothing of the
// old account's sign-in moves, and a stale copy from an earlier switch is
// replaced.
func TestCarryMovesTheConversationAndNeverTheSignIn(t *testing.T) {
	from, to := filepath.Join(t.TempDir(), "a", "claude"), filepath.Join(t.TempDir(), "b", "claude")
	const id = "be06d3af-d403-4f2f-8e0d-f369834571af"
	project := "-Users-someone-work"
	write(t, filepath.Join(from, ".credentials.json"), `{"secret":"a"}`)
	write(t, filepath.Join(from, ".claude.json"), `{"oauthAccount":{"accountUuid":"a"}}`)
	write(t, filepath.Join(from, "projects", project, id+".jsonl"), "history\n")
	write(t, filepath.Join(from, "projects", project, id, "subagents", "agent-1.jsonl"), "sub-agent\n")
	write(t, filepath.Join(from, "projects", project, "other.jsonl"), "another conversation\n")
	write(t, filepath.Join(to, ".credentials.json"), `{"secret":"b"}`)
	write(t, filepath.Join(to, "projects", project, id, "subagents", "stale.jsonl"), "stale\n")
	write(t, filepath.Join(to, "projects", project, id+".jsonl"), "stale\n")

	resume, err := Adapter{}.Carry(agent.Open{Env: []string{"CLAUDE_CONFIG_DIR=" + from}}, agent.Open{Env: []string{"HOME=/h", "CLAUDE_CONFIG_DIR=" + to}}, id)
	if err != nil || resume != id {
		t.Fatalf("carry: %q %v", resume, err)
	}
	if got := read(t, filepath.Join(to, "projects", project, id+".jsonl")); got != "history\n" {
		t.Fatalf("transcript %q", got)
	}
	if got := read(t, filepath.Join(to, "projects", project, id, "subagents", "agent-1.jsonl")); got != "sub-agent\n" {
		t.Fatalf("sub-agent transcript %q", got)
	}
	if _, err = os.Stat(filepath.Join(to, "projects", project, id, "subagents", "stale.jsonl")); !os.IsNotExist(err) {
		t.Fatal("a stale copy survived")
	}
	if got := read(t, filepath.Join(to, ".credentials.json")); got != `{"secret":"b"}` {
		t.Fatalf("the new account's sign-in changed: %q", got)
	}
	for _, other := range []string{".claude.json", filepath.Join("projects", project, "other.jsonl")} {
		if _, err = os.Stat(filepath.Join(to, other)); !os.IsNotExist(err) {
			t.Fatalf("%s carried", other)
		}
	}
	if info, err := os.Stat(filepath.Join(to, "projects", project, id+".jsonl")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("transcript not owner-only: %v %v", info.Mode(), err)
	}
}

func TestCarryRefusesWhatItCannotMove(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	withDir := func(dir string) agent.Open { return agent.Open{Env: []string{"CLAUDE_CONFIG_DIR=" + dir}} }
	write(t, filepath.Join(from, "projects", "p", "abcdef12-0000.jsonl"), "x")
	for name, c := range map[string]struct {
		from, to agent.Open
		id       string
	}{
		"a path for an id":   {withDir(from), withDir(to), "../../.credentials"},
		"no session":         {withDir(from), withDir(to), ""},
		"missing transcript": {withDir(from), withDir(to), "missing-session-id"},
		"a shared sign-in":   {agent.Open{}, withDir(to), "abcdef12-0000"},
	} {
		if _, err := (Adapter{}).Carry(c.from, c.to, c.id); err == nil {
			t.Errorf("%s: carried", name)
		}
	}
	// The same directory: nothing to move.
	if resume, err := (Adapter{}).Carry(withDir(from), withDir(from), "abcdef12-0000"); err != nil || resume != "abcdef12-0000" {
		t.Fatalf("%q %v", resume, err)
	}
}
