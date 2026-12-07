package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
)

// StateRelocation counts what RelocateState rewrote.
type StateRelocation struct{ RepositoryRequests, ConversationStarts int }

// RelocateState rewrites the paths in the Runner's own request stores under
// state after the folders moved (ENVIRONMENTS.md, "Move the environments"):
// the repositories an agent asked for (repository-requests.json: where each
// one was added, and the local folder a pending request proposes) and the
// conversations an agent asked the person to start (conversation-starts.json:
// the directory a pending request outside a workspace starts in). Both are
// read without applying startup recovery and saved normally, so answered requests past their
// retention are dropped as on any save. move maps a path from before the move
// to where it is now. No Runner may own state; it may be run again.
func RelocateState(state string, move func(string) string) (StateRelocation, error) {
	var done StateRelocation
	if !filepath.IsAbs(state) {
		return done, errors.New("absolute state required")
	}
	set := func(field *string, changed *bool) {
		if now := move(*field); now != *field {
			*field, *changed = now, true
		}
	}
	requests, err := loadRepositoryRequests(filepath.Join(state, "repository-requests.json"))
	if err != nil {
		return done, err
	}
	for _, r := range requests.items {
		changed := false
		for i := range r.Candidates {
			set(&r.Candidates[i].LocalPath, &changed)
		}
		for i := range r.Added {
			set(&r.Added[i].Path, &changed)
			set(&r.Added[i].Home, &changed)
		}
		if changed {
			done.RepositoryRequests++
		}
	}
	if done.RepositoryRequests > 0 {
		if err = requests.saveLocked(); err != nil {
			return done, err
		}
	}
	starts, err := openConversationStarts(filepath.Join(state, "conversation-starts.json"))
	if err != nil {
		return done, err
	}
	for _, r := range starts.items {
		changed := false
		set(&r.Cwd, &changed)
		if changed {
			done.ConversationStarts++
		}
	}
	if done.ConversationStarts > 0 {
		if err = starts.saveLocked(); err != nil {
			return done, err
		}
	}
	// The worktree folder the workspaces are in (checkWorktreeRoot) moves with them.
	record := filepath.Join(state, worktreeRootRecord)
	if data, err := os.ReadFile(record); err == nil {
		var was struct {
			WorktreeRoot string `json:"worktreeRoot"`
		}
		if err = json.Unmarshal(data, &was); err != nil {
			return done, fmt.Errorf("%s: %w", record, err)
		}
		if now := move(was.WorktreeRoot); now != was.WorktreeRoot {
			out, _ := json.Marshal(map[string]string{"worktreeRoot": now})
			if err = writeFileAtomic(record, out); err != nil {
				return done, err
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return done, err
	}
	return done, nil
}

// RelocateConfig rewrites the paths a Runner configuration file names after
// the folders moved: every path setting of Config, each profile's home and
// token file, each repository's folder and home. It reports whether the file
// changed. Only the settings whose value moved are replaced, as Config writes
// them; everything else in the file, including settings Config does not hold
// (remote, read in work.go), is kept as it was written. A missing file is not
// an error, and a file that names nothing under the moved folder is left
// untouched.
func RelocateConfig(path string, move func(string) string) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var cfg Config
	if err = json.Unmarshal(data, &cfg); err != nil {
		return false, fmt.Errorf("runner configuration %s: %w", path, err)
	}
	before, err := configSettings(cfg)
	if err != nil {
		return false, err
	}
	for _, field := range []*string{&cfg.SnippetCommand, &cfg.SnippetDirectory, &cfg.SubscriptionState, &cfg.Worker, &cfg.BrowserWorker, &cfg.ProcessFile, &cfg.ActionsFile, &cfg.ThemeDirectory, &cfg.DocsDirectory, &cfg.CodexBinary, &cfg.ClaudeBinary, &cfg.Node, &cfg.WorktreeRoot, &cfg.HomeCheckoutRoot} {
		*field = move(*field)
	}
	for i := range cfg.Profiles {
		cfg.Profiles[i].Home, cfg.Profiles[i].TokenFile = move(cfg.Profiles[i].Home), move(cfg.Profiles[i].TokenFile)
	}
	for i := range cfg.Repositories {
		cfg.Repositories[i].Path, cfg.Repositories[i].Home = move(cfg.Repositories[i].Path), move(cfg.Repositories[i].Home)
	}
	after, err := configSettings(cfg)
	if err != nil {
		return false, err
	}
	var file map[string]json.RawMessage
	if err = json.Unmarshal(data, &file); err != nil {
		return false, fmt.Errorf("runner configuration %s: %w", path, err)
	}
	changed := false
	for key, value := range after {
		if _, written := file[key]; written && !bytes.Equal(before[key], value) {
			file[key], changed = value, true
		}
	}
	if !changed {
		return false, nil
	}
	if data, err = json.MarshalIndent(file, "", "  "); err != nil {
		return false, err
	}
	return true, atomicfile.WriteFile(path, data)
}

// configSettings is cfg as Config writes it, by setting.
func configSettings(cfg Config) (map[string]json.RawMessage, error) {
	data, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	var settings map[string]json.RawMessage
	return settings, json.Unmarshal(data, &settings)
}
