package installation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type storageCase struct {
	Name    string            `json:"name"`
	Env     map[string]string `json:"env"`
	Storage *string           `json:"storage"`
	Error   string            `json:"error"`
	Expect  struct {
		App           string            `json:"app"`
		AppFrom       string            `json:"appFrom"`
		Worktrees     map[string]string `json:"worktrees"`
		WorktreesFrom json.RawMessage   `json:"worktreesFrom"`
	} `json:"expect"`
}

// The installed release follows the rule the launchers follow
// (scripts/storage.mjs reads the same cases).
func TestStorageMovesTheInstalledReleasesData(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "storage-cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []storageCase `json:"cases"`
	}
	if err = json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range file.Cases {
		t.Run(c.Name, func(t *testing.T) {
			home := t.TempDir()
			if c.Storage != nil {
				dir := filepath.Join(home, ".config", "lazybox")
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, StorageFile), []byte(*c.Storage), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			getenv := func(name string) string {
				if name == "HOME" {
					return home
				}
				return c.Env[name]
			}
			p, err := PathsFor("darwin", getenv)
			if c.Error != "" {
				if err == nil || !strings.Contains(err.Error(), c.Error) || !strings.Contains(err.Error(), StorageFile) {
					t.Fatalf("want an error naming %s and %q, got %v", StorageFile, c.Error, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			expand := func(s string) string { return strings.ReplaceAll(s, "$HOME", home) }
			if p.Support != expand(c.Expect.App) || p.SupportFrom != c.Expect.AppFrom {
				t.Errorf("app: %s (%s), want %s (%s)", p.Support, p.SupportFrom, expand(c.Expect.App), c.Expect.AppFrom)
			}
			if p.State != filepath.Join(p.Support, "state") {
				t.Errorf("state %s is not under the app's data %s", p.State, p.Support)
			}
			if want := from(t, c.Expect.WorktreesFrom, "lazybox"); p.Worktrees != expand(c.Expect.Worktrees["lazybox"]) || p.WorktreesFrom != want {
				t.Errorf("worktrees: %s (%s), want %s (%s)", p.Worktrees, p.WorktreesFrom, expand(c.Expect.Worktrees["lazybox"]), want)
			}
		})
	}
}

// from is where an environment's worktrees come from: one source for all, or
// one per environment.
func from(t *testing.T, raw json.RawMessage, environment string) string {
	t.Helper()
	var all string
	if json.Unmarshal(raw, &all) == nil {
		return all
	}
	var each map[string]string
	if err := json.Unmarshal(raw, &each); err != nil {
		t.Fatalf("worktreesFrom: %s", raw)
	}
	return each[environment]
}

// A test service never shares data with the real one, wherever it is.
func TestATestServiceKeepsItsOwnFolderInAMovedRoot(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "lazybox")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, StorageFile), []byte(`{"version":1,"app":"/data/app","workspaces":"/scratch"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := PathsFor("darwin", func(name string) string {
		return map[string]string{"HOME": home, LabelEnvironment: "qualify.1"}[name]
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.Support != "/data/app/Lazybox/services/qualify.1" || p.Worktrees != "/scratch/qualify.1" {
		t.Fatalf("a test service shares the real one's data: %+v", p)
	}
}

// Saving "workspaces" keeps every other choice in the file, and the installed
// release then resolves its worktrees there.
func TestSaveWorkspacesKeepsTheOtherSettings(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "lazybox")
	getenv := func(name string) string { return map[string]string{"HOME": home}[name] }
	// No file yet: one is made.
	if err := SaveWorkspaces(dir, "/scratch/lazybox-workspaces/"); err != nil {
		t.Fatal(err)
	}
	if p, err := PathsFor("darwin", getenv); err != nil || p.Worktrees != "/scratch/lazybox-workspaces/lazybox" || p.WorktreesFrom != FromStorage {
		t.Fatalf("after saving into no file: %+v %v", p, err)
	}
	if info, err := os.Stat(filepath.Join(dir, StorageFile)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("storage.json: %v %v", info, err)
	}
	written := `{"version": 1, "environments": "/data/environments", "app": "/data/app", "workspaces": "/old", "note": "mine"}`
	if err := os.WriteFile(filepath.Join(dir, StorageFile), []byte(written), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveWorkspaces(dir, "/new"); err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	data, _ := os.ReadFile(filepath.Join(dir, StorageFile))
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if file["workspaces"] != "/new" || file["environments"] != "/data/environments" || file["app"] != "/data/app" || file["note"] != "mine" || file["version"] != float64(1) {
		t.Fatalf("storage.json after saving: %s", data)
	}
	// A file Lazybox cannot use is never rewritten.
	broken := `{"version": 1, "app": "relative"}`
	if err := os.WriteFile(filepath.Join(dir, StorageFile), []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveWorkspaces(dir, "/new"); err == nil {
		t.Fatal("rewrote a storage.json it cannot read")
	}
	if data, _ = os.ReadFile(filepath.Join(dir, StorageFile)); string(data) != broken {
		t.Fatalf("a refused save changed the file: %s", data)
	}
	if err := SaveWorkspaces(dir, "relative"); err == nil {
		t.Fatal("saved a relative path")
	}
}
