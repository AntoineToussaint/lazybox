package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/toolshell"
)

// Every agent's shell commands run through the Runner's launcher, which
// stops what a command leaves running (internal/toolshell).
func TestAgentsShellCommandsRunThroughTheLauncher(t *testing.T) {
	state := t.TempDir()
	b, err := New(Config{State: state})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	launcher := filepath.Join(state, "bin", "lazybox-tool-shell")
	if info, err := os.Stat(launcher); err != nil || info.Mode()&0o111 == 0 {
		t.Fatalf("no launcher: %v", err)
	}
	var prefix string
	for _, entry := range b.executionEnv([]string{"PATH=/bin"}, "fixture-session", "") {
		if value, ok := strings.CutPrefix(entry, toolshell.PrefixVariable+"="); ok {
			prefix = value
		}
	}
	if prefix != launcher {
		t.Fatalf("an agent's environment names %q, not the launcher %q", prefix, launcher)
	}
}
