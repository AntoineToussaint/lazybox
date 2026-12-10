package installation

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// StorageFile is where the person says where Lazybox keeps its data, beside
// the Runner locators in the config directory (~/.config/lazybox), so every
// launcher, the CLI, the installed service and every checkout read the same
// answer (ENVIRONMENTS.md "Where Lazybox keeps its data"). The launchers
// (scripts/storage.mjs) read it by the same rule; testdata/storage-cases.json
// holds the cases both are tested against.
const StorageFile = "storage.json"

// Storage is storage.json. Every field is optional; an empty one keeps the
// default.
type Storage struct {
	Version int `json:"version"`
	// Environments is the root of the Dev and Working environments a
	// checkout runs (default <checkout>/.cache/environments).
	// LAZYBOX_V2_ENVIRONMENTS, when set, wins.
	Environments string `json:"environments,omitempty"`
	// App is the folder the installed release keeps its data folder in:
	// <app>/Lazybox (<app>/lazybox on Linux), as the default is Lazybox in
	// ~/Library/Application Support ($XDG_DATA_HOME on Linux). Lazybox owns
	// only that child: the folder named may hold anything else.
	App string `json:"app,omitempty"`
	// Workspaces is where workspaces' worktrees go: the installed release's
	// in <workspaces>/lazybox, and Dev's and Working's in <workspaces>/dev
	// and /working when they run in the root Environments names (another
	// root, such as a test's isolated one, keeps its own, so two Runners
	// never share a folder). Worktrees are the bulk of the data and can be
	// recreated from Git, so they may live apart from the state, which cannot.
	Workspaces string `json:"workspaces,omitempty"`
}

// Where a resolved path came from, as doctor and `make environments` say it.
const (
	FromDefault     = "default"
	FromStorage     = StorageFile
	FromEnvironment = "environment"
)

// StorageError is a storage.json Lazybox cannot use: doctor names the file
// and what to fix rather than a missing release.
type StorageError struct {
	Path string
	Err  error
}

func (e *StorageError) Error() string { return e.Path + ": " + e.Err.Error() }
func (e *StorageError) Unwrap() error { return e.Err }

// ReadStorage reads storage.json from configDir. A missing file is the
// defaults. A file that cannot be read, is not JSON, or names a relative
// path is an error, never the defaults: starting on the default root while
// the person chose another would open an empty Lazybox beside their data.
func ReadStorage(configDir string) (Storage, error) {
	path := filepath.Join(configDir, StorageFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Storage{}, nil
	}
	if err != nil {
		return Storage{}, &StorageError{path, err}
	}
	var s Storage
	if err = json.Unmarshal(data, &s); err != nil {
		return Storage{}, &StorageError{path, fmt.Errorf("is not valid JSON: %w", err)}
	}
	if s.Version != 1 {
		return Storage{}, &StorageError{path, errors.New("version must be 1")}
	}
	for _, field := range []struct{ name, value string }{{"environments", s.Environments}, {"app", s.App}, {"workspaces", s.Workspaces}} {
		if field.value != "" && !filepath.IsAbs(field.value) {
			return Storage{}, &StorageError{path, fmt.Errorf("%q must be an absolute path, not %q", field.name, field.value)}
		}
	}
	s.Environments, s.App, s.Workspaces = clean(s.Environments), clean(s.App), clean(s.Workspaces)
	return s, nil
}

// SaveWorkspaces sets "workspaces" in storage.json in configDir, creating the
// file when there is none and keeping every other setting as written. It is
// what `lazybox relocate --workspaces` saves once the installed app's
// worktrees are in <workspaces>/lazybox. A file ReadStorage refuses is not
// rewritten: the person's other choices in it would be lost.
func SaveWorkspaces(configDir, workspaces string) error {
	if !filepath.IsAbs(workspaces) {
		return fmt.Errorf("%q must be an absolute path, not %q", "workspaces", workspaces)
	}
	if _, err := ReadStorage(configDir); err != nil {
		return err
	}
	path := filepath.Join(configDir, StorageFile)
	file := map[string]json.RawMessage{"version": json.RawMessage("1")}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err = json.Unmarshal(data, &file); err != nil {
			return &StorageError{path, fmt.Errorf("is not valid JSON: %w", err)}
		}
	case !errors.Is(err, os.ErrNotExist):
		return &StorageError{path, err}
	}
	value, err := json.Marshal(filepath.Clean(workspaces))
	if err != nil {
		return err
	}
	file["workspaces"] = value
	if data, err = json.MarshalIndent(file, "", "  "); err != nil {
		return err
	}
	if err = os.MkdirAll(configDir, 0o700); err != nil {
		return err
	}
	return writeAtomic(path, append(data, '\n'), 0o600)
}

func clean(path string) string {
	if path == "" {
		return ""
	}
	return filepath.Clean(path)
}
