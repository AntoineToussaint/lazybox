package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/extensiontest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
)

// A Runner start updates an installed copy of an older version of a bundled
// example (Mission Planning 1.0.0, as Lazybox shipped it) to the version it
// ships now, and records it for Settings → Extensions.
func TestRunnerStartUpdatesAnOlderBundledExtension(t *testing.T) {
	config := t.TempDir()
	dir := filepath.Join(config, "extensions")
	extensiontest.Install(t, dir, "mission-planning")
	b, err := New(Config{State: t.TempDir(), CLIDir: t.TempDir(), ActionsFile: filepath.Join(config, "actions.yaml")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	snap := b.Extensions().Snapshot()
	if len(snap.Updated) != 1 || snap.Updated[0].ID != "mission-planning" || snap.Updated[0].OldVersion != "1.0.0" {
		t.Fatalf("updated %+v", snap.Updated)
	}
	info, _ := snap.Find("mission-planning")
	data, _ := os.ReadFile(filepath.Join(dir, "mission-planning", power.ExtensionManifestName))
	if info.Manifest.Version != snap.Updated[0].Version || !strings.Contains(string(data), "category: Mission & Orchestration") {
		t.Fatalf("not the shipped version: %s", data)
	}
}
